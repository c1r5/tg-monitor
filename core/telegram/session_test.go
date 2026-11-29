package telegram

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"go.etcd.io/bbolt"
)

func TestSessionLoadsBucketNamedAfterFile(t *testing.T) {
	dir := t.TempDir()
	promo := filepath.Join(dir, "promo")
	def := filepath.Join(dir, "default")
	writeSessionFile(t, promo, map[string][]byte{
		"promo":   []byte("sessao-promo"),
		"default": []byte("sessao-errada"),
	})
	writeSessionFile(t, def, map[string][]byte{
		"default": []byte("sessao-default"),
		"promo":   []byte("sessao-errada"),
	})

	c := NewTelegramClient(nil)
	ctx := context.Background()
	for _, tc := range []struct {
		path string
		want string
	}{
		{path: promo, want: "sessao-promo"},
		{path: def, want: "sessao-default"},
	} {
		store, appID, appHash, err := c.openSession(ctx, Options{Path: tc.path})
		if err != nil {
			t.Fatalf("%s: %v", tc.path, err)
		}
		got, err := store.LoadSession(ctx)
		c.closeSession(store)
		if err != nil {
			t.Fatalf("%s: %v", tc.path, err)
		}
		if string(got) != tc.want {
			t.Fatalf("%s: sessao %q", tc.path, got)
		}
		if appID != builtinAppID || appHash != builtinAppHash {
			t.Fatalf("%s: app %d %s", tc.path, appID, appHash)
		}
	}
}

func writeSessionFile(t *testing.T, path string, sessions map[string][]byte) {
	t.Helper()
	db, err := bbolt.Open(path, 0o600, &bbolt.Options{Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	err = db.Update(func(tx *bbolt.Tx) error {
		for name, session := range sessions {
			b, err := tx.CreateBucket([]byte(name))
			if err != nil {
				return err
			}
			if err := b.Put([]byte(sessionKey), session); err != nil {
				return err
			}
			if err := b.Put([]byte(appKey), []byte(appBuiltin)); err != nil {
				return err
			}
		}
		return nil
	})
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestRunReusesTheOpenClient(t *testing.T) {
	c := NewTelegramClient(nil)
	sentinel := tg.NewClient(reuseInvoker{})
	c.setCurrent(sentinel)

	var seen int
	err := c.Run(context.Background(), func(ctx context.Context) error {
		for range 2 {
			if err := c.withAPI(ctx, func(_ context.Context, api *tg.Client) error {
				if api != sentinel {
					t.Fatal("abriu outro cliente")
				}
				seen++
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen != 2 {
		t.Fatalf("chamadas: %d", seen)
	}
}

type reuseInvoker struct{}

func (reuseInvoker) Invoke(context.Context, bin.Encoder, bin.Decoder) error { return nil }
