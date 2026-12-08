package telegram

import (
	"bytes"
	"context"
	"errors"
	"io"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/c1r5/tg-monitor/core/model"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

type fakeClock struct {
	mu sync.Mutex
	at time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{at: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

func newMediaClient(rpc *streamRPC, opts Options) *TelegramClient {
	return newMediaClientAt(rpc, opts, nil)
}

func newMediaClientAt(rpc *streamRPC, opts Options, now func() time.Time) *TelegramClient {
	c := NewTelegramClient(nil)
	c.setClock(now)
	c.Configure(opts)
	c.setCurrent(tg.NewClient(rpc))
	return c
}

func photoMedia(id int64, size int) *tg.MessageMediaPhoto {
	return &tg.MessageMediaPhoto{Photo: &tg.Photo{
		ID: id, AccessHash: id * 10, FileReference: []byte{byte(id)},
		Sizes: []tg.PhotoSizeClass{
			&tg.PhotoSize{Type: "y", W: 1280, H: 853, Size: size},
		},
	}}
}

func TestMediaCache(t *testing.T) {
	ctx := context.Background()
	channelChat := model.Chat{PeerType: model.PeerChannel, PeerID: peerID(7), AccessHash: 70}
	want := model.Image{MimeType: "image/jpeg", Width: 1280, Height: 853, Size: 4800}
	body := bytes.Repeat([]byte{0xab}, int(want.Size))
	expired := tgerr.New(400, tg.ErrFileReferenceExpired)

	// Quatro leituras de metadados: a janela de 15min vale para as três primeiras.
	clock := newFakeClock()
	rpc := &streamRPC{media: map[int]tg.MessageMediaClass{100: photoMedia(55, 4800)}, chunks: [][]byte{body}}
	c := newMediaClientAt(rpc, Options{MediaTTL: 15 * time.Minute}, clock.now)
	for _, step := range []struct {
		name      string
		advance   time.Duration
		wantReads int
	}{
		{name: "primeira", wantReads: 1},
		{name: "segunda", wantReads: 1},
		{name: "terceira", wantReads: 1},
		{name: "depois da janela", advance: 15*time.Minute + time.Second, wantReads: 2},
	} {
		clock.advance(step.advance)
		image, err := c.Metadata(ctx, channelChat, 100)
		if err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if image != want {
			t.Fatalf("%s: imagem %+v, queria %+v", step.name, image, want)
		}
		if len(rpc.messageIDs) != step.wantReads {
			t.Fatalf("%s: leituras %d, queria %d", step.name, len(rpc.messageIDs), step.wantReads)
		}
		if len(rpc.fileCalls) != 0 {
			t.Fatalf("%s: metadados baixaram %d partes", step.name, len(rpc.fileCalls))
		}
	}

	// Duas chamadas simultâneas com o cache vazio leem uma vez só. A primeira
	// leitura fica presa até a segunda entrar na mesma chamada.
	rpc = &streamRPC{media: map[int]tg.MessageMediaClass{100: photoMedia(55, 4800)}}
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	rpc.beforeReply = func() {
		once.Do(func() { close(entered) })
		<-release
	}
	c = newMediaClient(rpc, Options{})
	images := make([]model.Image, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		images[0], errs[0] = c.Metadata(ctx, channelChat, 100)
	}()
	<-entered
	wg.Add(1)
	go func() {
		defer wg.Done()
		images[1], errs[1] = c.Metadata(ctx, channelChat, 100)
	}()
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	for i := range images {
		if errs[i] != nil {
			t.Fatalf("concorrente %d: %v", i, errs[i])
		}
		if images[i] != want {
			t.Fatalf("concorrente %d: imagem %+v", i, images[i])
		}
	}
	if len(rpc.messageIDs) != 1 {
		t.Fatalf("concorrentes: leituras %d, queria 1", len(rpc.messageIDs))
	}

	// Open devolve os metadados e o corpo inteiro.
	rpc = &streamRPC{media: map[int]tg.MessageMediaClass{100: photoMedia(55, 4800)}, chunks: [][]byte{body}}
	c = newMediaClient(rpc, Options{})
	image, reader, err := c.Open(ctx, channelChat, 100)
	if err != nil {
		t.Fatalf("abrir: %v", err)
	}
	if image != want {
		t.Fatalf("abrir: imagem %+v, queria %+v", image, want)
	}
	got, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("ler: %v", err)
	}
	if len(got) != int(image.Size) || !bytes.Equal(got, body) {
		t.Fatalf("ler: %d bytes, queria %d", len(got), image.Size)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("fechar: %v", err)
	}
	if len(rpc.messageIDs) != 1 || len(rpc.fileCalls) != 1 {
		t.Fatalf("abrir: leituras %d, downloads %d", len(rpc.messageIDs), len(rpc.fileCalls))
	}

	// Referência vencida na primeira tentativa: relê e baixa de novo.
	rpc = &streamRPC{
		media:    map[int]tg.MessageMediaClass{100: photoMedia(55, 4800)},
		chunks:   [][]byte{body},
		fileErrs: []error{expired},
	}
	c = newMediaClient(rpc, Options{})
	image, reader, err = c.Open(ctx, channelChat, 100)
	if err != nil {
		t.Fatalf("vencida: abrir: %v", err)
	}
	if image != want {
		t.Fatalf("vencida: imagem %+v, queria %+v", image, want)
	}
	got, err = io.ReadAll(reader)
	if err != nil {
		t.Fatalf("vencida: ler: %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Fatalf("vencida: %d bytes, queria %d", len(got), len(body))
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("vencida: fechar: %v", err)
	}
	if len(rpc.messageIDs) != 2 || len(rpc.fileCalls) != 2 {
		t.Fatalf("vencida: leituras %d, downloads %d", len(rpc.messageIDs), len(rpc.fileCalls))
	}
	image, err = c.Metadata(ctx, channelChat, 100)
	if err != nil {
		t.Fatalf("vencida: metadados: %v", err)
	}
	if image != want {
		t.Fatalf("vencida: imagem %+v depois da troca", image)
	}
	if len(rpc.messageIDs) != 2 {
		t.Fatalf("vencida: leituras %d depois da troca, queria 2", len(rpc.messageIDs))
	}

	// Referência vencida nas duas tentativas: o erro chega ao leitor.
	rpc = &streamRPC{
		media:    map[int]tg.MessageMediaClass{100: photoMedia(55, 4800)},
		fileErrs: []error{expired, expired},
	}
	c = newMediaClient(rpc, Options{})
	image, reader, err = c.Open(ctx, channelChat, 100)
	if err != nil {
		t.Fatalf("duas vezes: abrir: %v", err)
	}
	if image != want {
		t.Fatalf("duas vezes: imagem %+v", image)
	}
	got, err = io.ReadAll(reader)
	if !tgerr.Is(err, tg.ErrFileReferenceExpired) {
		t.Fatalf("duas vezes: erro %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("duas vezes: %d bytes", len(got))
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("duas vezes: fechar: %v", err)
	}
	if len(rpc.messageIDs) != 2 || len(rpc.fileCalls) != 2 {
		t.Fatalf("duas vezes: leituras %d, downloads %d", len(rpc.messageIDs), len(rpc.fileCalls))
	}

	// Teto de duas entradas: a mais antiga sai e volta a ser lida.
	rpc = &streamRPC{media: map[int]tg.MessageMediaClass{
		100: photoMedia(55, 4800),
		101: photoMedia(56, 4900),
		102: photoMedia(57, 5000),
	}}
	c = newMediaClient(rpc, Options{MediaCacheSize: 2})
	for _, id := range []int64{100, 101, 102, 100} {
		if _, err := c.Metadata(ctx, channelChat, id); err != nil {
			t.Fatalf("teto %d: %v", id, err)
		}
	}
	wantIDs := []int{100, 101, 102, 100}
	if len(rpc.messageIDs) != len(wantIDs) {
		t.Fatalf("teto: leituras %v, queria %v", rpc.messageIDs, wantIDs)
	}
	for i, id := range wantIDs {
		if rpc.messageIDs[i] != id {
			t.Fatalf("teto: leituras %v, queria %v", rpc.messageIDs, wantIDs)
		}
	}

	// Corpo com tamanho diferente do anunciado: o leitor recebe erro em vez de truncar.
	rpc = &streamRPC{media: map[int]tg.MessageMediaClass{100: photoMedia(55, 4800)}, chunks: [][]byte{body[:100]}}
	c = newMediaClient(rpc, Options{})
	if _, reader, err = c.Open(ctx, channelChat, 100); err != nil {
		t.Fatalf("tamanho: abrir: %v", err)
	}
	if got, err = io.ReadAll(reader); err == nil {
		t.Fatalf("tamanho: %d bytes sem erro", len(got))
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("tamanho: fechar: %v", err)
	}

	// Fechar antes de ler tudo libera o download e não trava.
	big := bytes.Repeat([]byte{0xcd}, 512*1024+1024)
	rpc = &streamRPC{media: map[int]tg.MessageMediaClass{100: photoMedia(55, 4800)}, chunks: [][]byte{big}}
	c = newMediaClient(rpc, Options{})
	before := runtime.NumGoroutine()
	_, reader, err = c.Open(ctx, channelChat, 100)
	if err != nil {
		t.Fatalf("fechar cedo: abrir: %v", err)
	}
	if _, err := reader.Read(make([]byte, 10)); err != nil {
		t.Fatalf("fechar cedo: primeira leitura: %v", err)
	}
	closed := make(chan error, 1)
	go func() { closed <- reader.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("fechar cedo: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fechar cedo: Close não retornou")
	}
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before {
		if time.Now().After(deadline) {
			t.Fatalf("fechar cedo: %d goroutines, antes %d", runtime.NumGoroutine(), before)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := reader.Read(make([]byte, 1)); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("fechar cedo: leitura depois do Close: %v", err)
	}
}
