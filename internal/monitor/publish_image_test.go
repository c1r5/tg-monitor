package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/c1r5/tg-monitor/core/model"
	"github.com/c1r5/tg-monitor/pkgs/module"
)

type fakeRegistry struct {
	id     string
	err    error
	saves  int
	peer   string
	peerID int64
	msgID  int64
	now    int64
}

func (f *fakeRegistry) Save(_ context.Context, peerType string, peerID, messageID, now int64) (string, error) {
	f.saves++
	f.peer = peerType
	f.peerID = peerID
	f.msgID = messageID
	f.now = now
	if f.err != nil {
		return "", f.err
	}
	return f.id, nil
}

func (f *fakeRegistry) Resolve(context.Context, string) (string, int64, int64, bool, error) {
	return "", 0, 0, false, nil
}

func TestPublishImage(t *testing.T) {
	ctx := context.Background()
	store := openRoundDB(t)
	publisher := &fakePublisher{}
	registry := &fakeRegistry{id: "0f8fad5b-d9cb-469f-a165-70867728950e"}
	mod := NewModule(module.ModuleOptions{
		Store: store, Dialogs: &fakeDialogs{}, Joiner: &fakeJoiner{}, History: &fakeHistory{}, Publisher: publisher,
		WithImages: true, Images: registry,
	})
	photo := &model.Image{MimeType: "image/jpeg", Width: 1280, Height: 720, Size: 2048, FileName: "foto.jpg"}

	// 1. Com a flag e imagem, o payload aponta para o id do registro.
	peer := model.Peer{ID: 7, Type: model.PeerChannel, Title: "Fotos"}
	msg := model.HistoryMessage{ID: 50, Date: 500, Text: "oi", HasAttachment: true, Image: photo}
	if err := mod.Live(ctx, peer, msg, 1000); err != nil {
		t.Fatal(err)
	}
	if len(publisher.msgs) != 1 {
		t.Fatalf("publicadas: %+v", publisher.msgs)
	}
	got := publisher.msgs[0].Image
	if got == nil {
		t.Fatalf("payload sem imagem: %+v", publisher.msgs[0])
	}
	if got.Path != "/images/0f8fad5b-d9cb-469f-a165-70867728950e" || got.Mime != "image/jpeg" || got.Width != 1280 || got.Height != 720 || got.Size != 2048 || got.Name != "foto.jpg" {
		t.Fatalf("imagem publicada: %+v", got)
	}
	if registry.saves != 1 || registry.peer != model.PeerChannel || registry.peerID != 7 || registry.msgID != 50 || registry.now != 1000 {
		t.Fatalf("chamada ao registro: saves=%d peer=%s/%d msg=%d now=%d", registry.saves, registry.peer, registry.peerID, registry.msgID, registry.now)
	}

	// 2. Com a flag e sem imagem, o payload segue igual e o registro não é chamado.
	peer = model.Peer{ID: 8, Type: model.PeerChannel, Title: "Sem foto"}
	before := registry.saves
	if err := mod.Live(ctx, peer, model.HistoryMessage{ID: 60, Date: 600, Text: "texto"}, 1100); err != nil {
		t.Fatal(err)
	}
	if len(publisher.msgs) != 2 {
		t.Fatalf("publicadas: %+v", publisher.msgs)
	}
	if publisher.msgs[1].Image != nil {
		t.Fatalf("payload com imagem: %+v", publisher.msgs[1])
	}
	if registry.saves != before {
		t.Fatalf("registro chamado sem imagem: %d", registry.saves)
	}
	assertNoImageKey(t, publisher.msgs[1])

	// 3. Sem a flag, a mensagem com imagem não registra nada nem publica a chave.
	plain := NewModule(module.ModuleOptions{
		Store: store, Dialogs: &fakeDialogs{}, Joiner: &fakeJoiner{}, History: &fakeHistory{}, Publisher: publisher,
	})
	before = registry.saves
	peer = model.Peer{ID: 9, Type: model.PeerChannel, Title: "Desligado"}
	if err := plain.Live(ctx, peer, model.HistoryMessage{ID: 70, Date: 700, Text: "oi", HasAttachment: true, Image: photo}, 1200); err != nil {
		t.Fatal(err)
	}
	if len(publisher.msgs) != 3 {
		t.Fatalf("publicadas: %+v", publisher.msgs)
	}
	if publisher.msgs[2].Image != nil {
		t.Fatalf("payload com imagem sem a flag: %+v", publisher.msgs[2])
	}
	if registry.saves != before {
		t.Fatalf("registro chamado sem a flag: %d", registry.saves)
	}
	assertNoImageKey(t, publisher.msgs[2])

	// 4. Falha no registro grava last_error e não avança a marca.
	registry.err = errors.New("registro fora")
	peer = model.Peer{ID: 10, Type: model.PeerChannel, Title: "Falha"}
	if err := mod.Live(ctx, peer, model.HistoryMessage{ID: 80, Date: 800, Text: "oi", HasAttachment: true, Image: photo}, 1300); err != nil {
		t.Fatal(err)
	}
	if len(publisher.msgs) != 3 {
		t.Fatalf("publicadas na falha: %+v", publisher.msgs)
	}
	rows, err := store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	row := peerRow(t, rows, model.PeerChannel, 10)
	if row.LastMessageID != 0 || row.LastError != "registro fora" {
		t.Fatalf("marca na falha do registro: %+v", row)
	}

	// 5. O JSON sem a flag é o mesmo de antes do campo novo.
	want, err := json.Marshal(model.Published{
		MessageID:     70,
		Date:          700,
		Text:          "oi",
		HasAttachment: true,
		PeerID:        9,
		PeerType:      model.PeerChannel,
		Title:         "Desligado",
	})
	if err != nil {
		t.Fatal(err)
	}
	have, err := json.Marshal(publisher.msgs[2])
	if err != nil {
		t.Fatal(err)
	}
	if string(have) != string(want) {
		t.Fatalf("json sem a flag: %s, esperado %s", have, want)
	}
}

func assertNoImageKey(t *testing.T, msg model.Published) {
	t.Helper()
	body, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["image"]; ok {
		t.Fatalf("chave image presente: %s", body)
	}
}
