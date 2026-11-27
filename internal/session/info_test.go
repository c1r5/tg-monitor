package session

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/c1r5/tg-feed/core/model"
	"github.com/c1r5/tg-feed/core/telegram"
	"github.com/c1r5/tg-feed/pkgs/module"
)

type fakeReader struct {
	account model.Account
	err     error
}

func (f fakeReader) Account(context.Context) (model.Account, error) {
	return f.account, f.err
}

func TestSessionInfo(t *testing.T) {
	account := model.Account{
		ID:        42,
		Username:  "alice",
		FirstName: "Alice",
		LastName:  "Liddell",
		Phone:     "+100",
		Bot:       false,
	}

	t.Run("active text", func(t *testing.T) {
		svc := newService(module.ModuleOptions{Session: fakeReader{account: account}})
		var buf bytes.Buffer
		if err := runInfo(context.Background(), &buf, svc, false); err != nil {
			t.Fatalf("runInfo: %v", err)
		}
		got := buf.String()
		for _, want := range []string{
			"Session status: active",
			"Username: alice",
			"UserID: 42",
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q in %q", want, got)
			}
		}
	})

	t.Run("inactive text on unauthorized", func(t *testing.T) {
		svc := newService(module.ModuleOptions{Session: fakeReader{err: telegram.ErrUnauthorized}})
		var buf bytes.Buffer
		if err := runInfo(context.Background(), &buf, svc, false); err != nil {
			t.Fatalf("runInfo: %v", err)
		}
		got := buf.String()
		if !strings.Contains(got, "Session status: inactive") {
			t.Fatalf("expected inactive, got %q", got)
		}
		if strings.Contains(got, "UserID: 42") {
			t.Fatalf("inactive output should omit user id, got %q", got)
		}
	})

	t.Run("json account", func(t *testing.T) {
		svc := newService(module.ModuleOptions{Session: fakeReader{account: account}})
		var buf bytes.Buffer
		if err := runInfo(context.Background(), &buf, svc, true); err != nil {
			t.Fatalf("runInfo: %v", err)
		}
		got := buf.String()
		for _, want := range []string{
			`"id"`,
			`42`,
			`"username"`,
			`"alice"`,
			`"first_name"`,
			`"Alice"`,
			`"last_name"`,
			`"Liddell"`,
			`"phone"`,
			`"+100"`,
			`"bot"`,
			`false`,
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q in %q", want, got)
			}
		}
	})

	t.Run("json unauthorized returns error", func(t *testing.T) {
		svc := newService(module.ModuleOptions{Session: fakeReader{err: telegram.ErrUnauthorized}})
		err := runInfo(context.Background(), &bytes.Buffer{}, svc, true)
		if !errors.Is(err, telegram.ErrUnauthorized) {
			t.Fatalf("got %v, want ErrUnauthorized", err)
		}
	})
}
