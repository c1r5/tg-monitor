package images

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/c1r5/tg-monitor/core/model"
)

const (
	knownID   = "6f1c2a54-8b1e-4c47-9f0d-2d0e6b8f3a11"
	unknownID = "00000000-0000-4000-8000-000000000000"
	upperID   = "6F1C2A54-8B1E-4C47-9F0D-2D0E6B8F3A11"
	noImageID = "11111111-1111-4111-8111-111111111111"
	goneID    = "22222222-2222-4222-8222-222222222222"
	networkID = "33333333-3333-4333-8333-333333333333"
	brokenID  = "44444444-4444-4444-8444-444444444444"
	noSizeID  = "55555555-5555-4555-8555-555555555555"
	failingID = "66666666-6666-4666-8666-666666666666"
	noChatID  = "77777777-7777-4777-8777-777777777777"
	jpegType  = "image/jpeg"
	wantCache = "public, max-age=31536000, immutable"

	// brokenBodyKey marks the download that fails after the first byte.
	brokenBodyKey = model.PeerChannel + "/104"
)

var (
	imageBytes = []byte("bytes-da-imagem-anexada")
	errNetwork = errors.New("conexão com o Telegram caiu")
)

// fakeSource answers Metadata and Open from the same maps, keyed by peer type
// and message id. The counters prove which path a request took.
type fakeSource struct {
	mu        sync.Mutex
	metadata  map[string]model.Image
	errs      map[string]error
	body      []byte
	openCalls int
	metaCalls int
}

func (f *fakeSource) Metadata(_ context.Context, chat model.Chat, messageID int64) (model.Image, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.metaCalls++
	key := sourceKey(chat, messageID)
	if err, ok := f.errs[key]; ok {
		return model.Image{}, err
	}
	image, ok := f.metadata[key]
	if !ok {
		return model.Image{}, model.ErrNoImage
	}
	return image, nil
}

func (f *fakeSource) Open(_ context.Context, chat model.Chat, messageID int64) (model.Image, io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.openCalls++
	key := sourceKey(chat, messageID)
	if err, ok := f.errs[key]; ok {
		return model.Image{}, nil, err
	}
	image, ok := f.metadata[key]
	if !ok {
		return model.Image{}, nil, model.ErrNoImage
	}
	if key == brokenBodyKey {
		return image, io.NopCloser(&brokenReader{data: f.body}), nil
	}
	return image, io.NopCloser(bytes.NewReader(f.body)), nil
}

func (f *fakeSource) opens() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.openCalls
}

func (f *fakeSource) reads() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.metaCalls
}

// brokenReader hands out one chunk and then fails, so the copy stops after the
// headers were already sent.
type brokenReader struct {
	data []byte
	done bool
}

func (b *brokenReader) Read(p []byte) (int, error) {
	if b.done {
		return 0, errNetwork
	}
	b.done = true
	return copy(p, b.data), nil
}

func sourceKey(chat model.Chat, messageID int64) string {
	return chat.PeerType + "/" + strconv.FormatInt(messageID, 10)
}

// fakeRegistry resolves each id to the message that holds it.
type fakeRegistry struct {
	mu   sync.Mutex
	rows map[string]imageRow
	errs map[string]error
}

type imageRow struct {
	peerType  string
	peerID    int64
	messageID int64
}

func (f *fakeRegistry) Save(context.Context, string, int64, int64, int64) (string, error) {
	return "", errors.New("Save fora do escopo do servidor")
}

func (f *fakeRegistry) Resolve(_ context.Context, id string) (string, int64, int64, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err, ok := f.errs[id]; ok {
		return "", 0, 0, false, err
	}
	row, ok := f.rows[id]
	if !ok {
		return "", 0, 0, false, nil
	}
	return row.peerType, row.peerID, row.messageID, true, nil
}

// fakeChats returns the access hash the download needs for a channel. An
// unknown peer is a false row, so the handler answers 404.
type fakeChats struct {
	mu   sync.Mutex
	rows map[string]model.Chat
}

func (f *fakeChats) FindPeer(_ context.Context, peerType string, peerID int64) (model.Chat, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	chat, ok := f.rows[peerType+"/"+strconv.FormatInt(peerID, 10)]
	return chat, ok, nil
}

func TestImageServer(t *testing.T) {
	const (
		channelType = model.PeerChannel
		channelID   = int64(7)
		messageID   = int64(100)
	)

	source := &fakeSource{
		metadata: map[string]model.Image{
			channelType + "/100": {MimeType: jpegType, Width: 1280, Height: 853, Size: int64(len(imageBytes))},
			channelType + "/101": {MimeType: jpegType, Size: 900},
			channelType + "/102": {MimeType: jpegType, Size: 900},
			channelType + "/103": {MimeType: jpegType, Size: 900},
			channelType + "/104": {MimeType: jpegType, Size: int64(len(imageBytes))},
			channelType + "/105": {MimeType: jpegType},
		},
		errs: map[string]error{
			channelType + "/101": model.ErrNoImage,
			channelType + "/102": model.ErrMessageGone,
			channelType + "/103": errNetwork,
		},
		body: imageBytes,
	}
	registry := &fakeRegistry{rows: map[string]imageRow{
		knownID:   {peerType: channelType, peerID: channelID, messageID: messageID},
		noImageID: {peerType: channelType, peerID: channelID, messageID: 101},
		goneID:    {peerType: channelType, peerID: channelID, messageID: 102},
		networkID: {peerType: channelType, peerID: channelID, messageID: 103},
		brokenID:  {peerType: channelType, peerID: channelID, messageID: 104},
		noSizeID:  {peerType: channelType, peerID: channelID, messageID: 105},
		// A peer id with no row in chats, so FindPeer finds nothing.
		noChatID: {peerType: channelType, peerID: 999, messageID: 100},
	}}
	chats := &fakeChats{rows: map[string]model.Chat{
		channelType + "/7": {ID: 1, PeerType: channelType, PeerID: int64Ptr(channelID), AccessHash: 70},
	}}
	server := New(Options{
		Source:   source,
		Registry: registry,
		Chats:    chats,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	get := func(method, path string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return rec
	}

	// GET of a registered id streams the body with the caching headers.
	rec := get(http.MethodGet, "/images/"+knownID)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET: status %d, queria 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != jpegType {
		t.Fatalf("GET: Content-Type %q, queria %q", got, jpegType)
	}
	if got, want := rec.Header().Get("Content-Length"), strconv.Itoa(len(imageBytes)); got != want {
		t.Fatalf("GET: Content-Length %q, queria %q", got, want)
	}
	if got, want := rec.Header().Get("ETag"), `"`+knownID+`"`; got != want {
		t.Fatalf("GET: ETag %q, queria %q", got, want)
	}
	if got := rec.Header().Get("Cache-Control"); got != wantCache {
		t.Fatalf("GET: Cache-Control %q, queria %q", got, wantCache)
	}
	if !bytes.Equal(rec.Body.Bytes(), imageBytes) {
		t.Fatalf("GET: corpo %q, queria %q", rec.Body.String(), imageBytes)
	}
	if opens := source.opens(); opens != 1 {
		t.Fatalf("GET: Open chamado %d vez(es), queria 1", opens)
	}

	// HEAD answers the same headers from Metadata and leaves Open untouched.
	beforeHead := source.opens()
	rec = get(http.MethodHead, "/images/"+knownID)
	if rec.Code != http.StatusOK {
		t.Fatalf("HEAD: status %d, queria 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != jpegType {
		t.Fatalf("HEAD: Content-Type %q, queria %q", got, jpegType)
	}
	if got, want := rec.Header().Get("Content-Length"), strconv.Itoa(len(imageBytes)); got != want {
		t.Fatalf("HEAD: Content-Length %q, queria %q", got, want)
	}
	if got, want := rec.Header().Get("ETag"), `"`+knownID+`"`; got != want {
		t.Fatalf("HEAD: ETag %q, queria %q", got, want)
	}
	if got := rec.Header().Get("Cache-Control"); got != wantCache {
		t.Fatalf("HEAD: Cache-Control %q, queria %q", got, wantCache)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("HEAD: corpo %q, queria vazio", rec.Body.String())
	}
	if opens := source.opens(); opens != beforeHead {
		t.Fatalf("HEAD baixou: Open chamado %d vez(es), antes %d", opens, beforeHead)
	}
	if reads := source.reads(); reads != 1 {
		t.Fatalf("HEAD: Metadata chamado %d vez(es), queria 1", reads)
	}

	// An uppercase path reaches the same row: the handler lowercases before
	// resolving, and the registry only holds the lowercase key.
	rec = get(http.MethodGet, "/images/"+upperID)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET maiúsculo: status %d, queria 200", rec.Code)
	}
	if !bytes.Equal(rec.Body.Bytes(), imageBytes) {
		t.Fatalf("GET maiúsculo: corpo %q", rec.Body.String())
	}
	if got, want := rec.Header().Get("ETag"), `"`+knownID+`"`; got != want {
		t.Fatalf("GET maiúsculo: ETag %q, queria %q", got, want)
	}

	// An id with the uuid form but no row is 404 with the reason in the body.
	rec = get(http.MethodGet, "/images/"+unknownID)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET desconhecido: status %d, queria 404", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/plain") {
		t.Fatalf("GET desconhecido: Content-Type %q, queria text/plain", got)
	}
	if body := rec.Body.String(); !strings.Contains(body, "não encontrada") {
		t.Fatalf("GET desconhecido: corpo %q", body)
	}

	// A value outside the uuid form is a client error, so 400 and not 404.
	rec = get(http.MethodGet, "/images/nao-e-uuid")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("GET inválido: status %d, queria 400", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "inválido") {
		t.Fatalf("GET inválido: corpo %q", body)
	}

	// A message without an image, a deleted message and a download failure.
	for _, tc := range []struct {
		name string
		id   string
		want int
		body string
	}{
		{name: "sem imagem", id: noImageID, want: http.StatusNotFound, body: "sem imagem"},
		{name: "mensagem apagada", id: goneID, want: http.StatusNotFound, body: "não encontrada"},
		{name: "erro de rede", id: networkID, want: http.StatusBadGateway, body: "falha ao baixar"},
	} {
		rec = get(http.MethodGet, "/images/"+tc.id)
		if rec.Code != tc.want {
			t.Fatalf("%s: status %d, queria %d", tc.name, rec.Code, tc.want)
		}
		if body := rec.Body.String(); !strings.Contains(body, tc.body) {
			t.Fatalf("%s: corpo %q, esperava %q", tc.name, body, tc.body)
		}
	}

	// A download that fails after the header was sent finishes the response
	// with the partial body and does not try a second status.
	rec = get(http.MethodGet, "/images/"+brokenID)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET truncado: status %d, queria 200", rec.Code)
	}
	if !bytes.Equal(rec.Body.Bytes(), imageBytes) {
		t.Fatalf("GET truncado: corpo %q, queria %q", rec.Body.String(), imageBytes)
	}

	// An image whose metadata has no size goes out without Content-Length.
	rec = get(http.MethodGet, "/images/"+noSizeID)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET sem tamanho: status %d, queria 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Length"); got != "" {
		t.Fatalf("GET sem tamanho: Content-Length %q, queria vazio", got)
	}
	if !bytes.Equal(rec.Body.Bytes(), imageBytes) {
		t.Fatalf("GET sem tamanho: corpo %q", rec.Body.String())
	}

	// A registry failure is a server fault, not a missing image.
	registry.errs = map[string]error{failingID: errors.New("consulta ao banco falhou")}
	rec = get(http.MethodGet, "/images/"+failingID)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("GET registro quebrado: status %d, queria 500", rec.Code)
	}
	registry.errs = nil

	// An id that resolves to a peer with no chat row has no image to serve.
	rec = get(http.MethodGet, "/images/"+noChatID)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET sem chat: status %d, queria 404", rec.Code)
	}

	// Any other method on the image route is rejected with Allow.
	beforePost := source.opens()
	rec = get(http.MethodPost, "/images/"+knownID)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: status %d, queria 405", rec.Code)
	}
	if allow := rec.Header().Get("Allow"); !strings.Contains(allow, "GET") || !strings.Contains(allow, "HEAD") {
		t.Fatalf("POST: Allow %q, queria GET e HEAD", allow)
	}
	if opens := source.opens(); opens != beforePost {
		t.Fatalf("POST: Open chamado %d vez(es), queria %d", opens, beforePost)
	}

	// healthz answers without touching the source.
	rec = get(http.MethodGet, "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz: status %d, queria 200", rec.Code)
	}
	if body := rec.Body.String(); body != "ok\n" {
		t.Fatalf("healthz: corpo %q, queria %q", body, "ok\n")
	}

	// Run binds, serves, and returns nil once the context is cancelled.
	runner := New(Options{
		Addr:     "127.0.0.1:0",
		Source:   source,
		Registry: registry,
		Chats:    chats,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runner.Run(ctx) }()

	host, port, bound := waitAddr(t, runner)
	if !bound {
		t.Fatalf("Run não ligou em 2s: %q", runner.Addr())
	}
	if host != "127.0.0.1" || port == "0" {
		t.Fatalf("endereço ligado %q, queria 127.0.0.1 com porta escolhida", runner.Addr())
	}
	resp, err := http.Get("http://" + runner.Addr() + "/healthz")
	if err != nil {
		t.Fatalf("healthz no servidor ligado: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("ler healthz: %v", err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatalf("fechar healthz: %v", err)
	}
	if resp.StatusCode != http.StatusOK || string(body) != "ok\n" {
		t.Fatalf("healthz no servidor ligado: status %d corpo %q", resp.StatusCode, body)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run cancelado: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run não encerrou depois do cancelamento")
	}
}

// waitAddr waits for Run to bind and returns the host and port it reports.
func waitAddr(t *testing.T, server *Server) (string, string, bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		host, port, err := net.SplitHostPort(server.Addr())
		if err == nil && port != "0" {
			return host, port, true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return "", "", false
}

func int64Ptr(value int64) *int64 { return &value }
