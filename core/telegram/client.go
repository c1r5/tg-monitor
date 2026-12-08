package telegram

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/cenkalti/backoff/v4"
	"github.com/gotd/td/bin"
	gotd "github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/updates"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/iyear/tdl/core/middlewares/recovery"
	"github.com/iyear/tdl/core/middlewares/retry"
	"go.etcd.io/bbolt"
	"golang.org/x/sync/errgroup"
)

const (
	defaultNamespace = "default"
	sessionKey       = "session"
	appKey           = "app"

	appBuiltin = "builtin"
	appDesktop = "desktop"
)

// App pairs published in github.com/iyear/tdl/pkg/tclient/app.go.
const (
	builtinAppID   = 15055931
	builtinAppHash = "021d433426cbb920eeb95164498fe3d3"
	desktopAppID   = 2040
	desktopAppHash = "b18441a1ff607e10a989891a5462e627"
)

// Options points at the tdl bolt session file.
// Empty Path uses $HOME/.tdl/data/default. The bucket is the file name.
// Zero MediaTTL and MediaCacheSize take the media cache defaults.
type Options struct {
	Path           string
	MediaTTL       time.Duration
	MediaCacheSize int
}

// TelegramClient uses one tdl session. Run keeps that connection open.
// Calls made while Run is active reuse it.
type TelegramClient struct {
	setup Setup

	mu     sync.Mutex
	opts   Options
	api    *tg.Client
	now    func() time.Time
	media  *mediaCache
	onLive LiveFunc
	onGap  GapFunc
}

type activeKey struct{}

type active struct {
	client *TelegramClient
	api    *tg.Client
}

func NewTelegramClient(setup Setup) *TelegramClient {
	return &TelegramClient{setup: setup}
}

// Configure replaces options for the next session open. An open session is unchanged.
// The media cache starts empty with the new options, so entries of another
// session or another TTL never reach a caller.
func (c *TelegramClient) Configure(opts Options) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.opts = opts
	c.media = newMediaCache(opts, c.now)
}

// setClock replaces the cache clock. Tests use it to move the 15min window.
func (c *TelegramClient) setClock(now func() time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now
}

func (c *TelegramClient) mediaCache() *mediaCache {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.media == nil {
		c.media = newMediaCache(c.opts, c.now)
	}
	return c.media
}

// Run opens the session and keeps it open until fn returns.
// Dialogs, join, and history calls inside fn reuse this connection.
// Missing file, bucket, or key returns an error. Run does not create a session.
func (c *TelegramClient) Run(ctx context.Context, fn func(ctx context.Context) error) error {
	if fn == nil {
		return fmt.Errorf("fn nil")
	}
	return c.withAPI(ctx, func(ctx context.Context, _ *tg.Client) error { return fn(ctx) })
}

// WithClient runs fn on the open session. It opens one when Run is not active.
func (c *TelegramClient) WithClient(ctx context.Context, fn func(ctx context.Context) error) error {
	return c.Run(ctx, fn)
}

func (c *TelegramClient) withAPI(ctx context.Context, fn func(context.Context, *tg.Client) error) error {
	if api := c.current(); api != nil {
		return fn(ctx, api)
	}
	if cur, ok := ctx.Value(activeKey{}).(active); ok && cur.client == c {
		return fn(ctx, cur.api)
	}

	c.mu.Lock()
	opts := c.opts
	c.mu.Unlock()

	store, appID, appHash, err := c.openSession(ctx, opts)
	if err != nil {
		return err
	}
	defer c.closeSession(store)

	mgr := updates.New(updates.Config{
		Handler: liveHandler{client: c},
		OnChannelTooLong: func(channelID int64) {
			fn := c.gap()
			if fn == nil {
				return
			}
			if err := fn(context.Background(), channelID); err != nil {
				fmt.Fprintf(os.Stderr, "canal %d: %s\n", channelID, err)
			}
		},
	})
	tgOpts := gotd.Options{
		SessionStorage: store,
		UpdateHandler:  mgr,
		Middlewares: []gotd.Middleware{
			recovery.New(ctx, newBackoff()),
			retry.New(5),
			floodWait{},
		},
		ReconnectionBackoff: func() backoff.BackOff { return newBackoff() },
	}
	if c.setup != nil {
		c.setup(appID, appHash, &tgOpts)
	}

	client := gotd.NewClient(appID, appHash, tgOpts)
	return client.Run(ctx, func(ctx context.Context) error {
		status, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		if !status.Authorized {
			return ErrUnauthorized
		}
		if status.User == nil {
			return fmt.Errorf("conta ausente")
		}
		api := client.API()
		c.setCurrent(api)
		defer c.setCurrent(nil)
		group, ctx := errgroup.WithContext(ctx)
		group.Go(func() error {
			return mgr.Run(ctx, api, status.User.ID, updates.AuthOptions{IsBot: status.User.Bot})
		})
		group.Go(func() error {
			return fn(context.WithValue(ctx, activeKey{}, active{client: c, api: api}), api)
		})
		return group.Wait()
	})
}

func (c *TelegramClient) current() *tg.Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.api
}

func (c *TelegramClient) setCurrent(api *tg.Client) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.api = api
}

func (c *TelegramClient) openSession(ctx context.Context, opts Options) (*boltSession, int, string, error) {
	path, ns, err := opts.file()
	if err != nil {
		return nil, 0, "", err
	}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, 0, "", ErrUnauthorized
		}
		return nil, 0, "", fmt.Errorf("sessão %s: %w", path, err)
	}

	db, err := bbolt.Open(path, 0o600, &bbolt.Options{
		Timeout:      time.Second,
		FreelistType: bbolt.FreelistArrayType,
	})
	if err != nil {
		return nil, 0, "", fmt.Errorf("abrir sessão: %w", err)
	}

	store := &boltSession{db: db, bucket: []byte(ns)}
	if _, err := store.LoadSession(ctx); err != nil {
		c.closeSession(store)
		return nil, 0, "", err
	}
	appID, appHash, err := store.app()
	if err != nil {
		c.closeSession(store)
		return nil, 0, "", err
	}
	return store, appID, appHash, nil
}

func (c *TelegramClient) closeSession(store *boltSession) {
	_ = store.db.Close()
}

func (o Options) file() (path, namespace string, err error) {
	path = o.Path
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", err
		}
		path = filepath.Join(home, ".tdl", "data", defaultNamespace)
	}
	return path, filepath.Base(path), nil
}

func newBackoff() backoff.BackOff {
	b := backoff.NewExponentialBackOff()
	b.Multiplier = 1.1
	b.MaxInterval = 10 * time.Second
	b.MaxElapsedTime = 5 * time.Minute
	return b
}

const floodTries = 5

type floodWait struct {
	sleep func(context.Context, time.Duration) error
}

func (f floodWait) Handle(next tg.Invoker) gotd.InvokeFunc {
	return func(ctx context.Context, input bin.Encoder, output bin.Decoder) error {
		for try := 0; try < floodTries; try++ {
			err := next.Invoke(ctx, input, output)
			if err == nil {
				return nil
			}
			d, ok := tgerr.AsFloodWait(err)
			if !ok || d <= 0 {
				return err
			}
			if try == floodTries-1 {
				return err
			}
			if err := f.wait(ctx, d); err != nil {
				return err
			}
		}
		return nil
	}
}

func (f floodWait) wait(ctx context.Context, d time.Duration) error {
	// The server argument is whole seconds and can expire a moment early.
	d += time.Second
	if f.sleep != nil {
		return f.sleep(ctx, d)
	}
	fmt.Fprintf(os.Stderr, "FLOOD_WAIT %s\n", d.Truncate(time.Second))
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type boltSession struct {
	db     *bbolt.DB
	bucket []byte
}

func (s *boltSession) app() (int, string, error) {
	raw, ok, err := s.bytes(appKey)
	if err != nil {
		return 0, "", err
	}
	mode := appBuiltin
	if ok {
		mode = string(raw)
	}
	switch mode {
	case appBuiltin:
		return builtinAppID, builtinAppHash, nil
	case appDesktop:
		return desktopAppID, desktopAppHash, nil
	default:
		return 0, "", fmt.Errorf("app %s", mode)
	}
}

func (s *boltSession) LoadSession(context.Context) ([]byte, error) {
	val, ok, err := s.bytes(sessionKey)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("chave %s ausente", sessionKey)
	}
	return val, nil
}

func (s *boltSession) bytes(key string) ([]byte, bool, error) {
	var val []byte
	var found bool
	err := s.db.View(func(tx *bbolt.Tx) error {
		b := tx.Bucket(s.bucket)
		if b == nil {
			return fmt.Errorf("bucket %s ausente", s.bucket)
		}
		v := b.Get([]byte(key))
		if v == nil {
			return nil
		}
		val = append([]byte(nil), v...)
		found = true
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return val, found, nil
}

func (s *boltSession) StoreSession(_ context.Context, data []byte) error {
	return s.db.Update(func(tx *bbolt.Tx) error {
		b := tx.Bucket(s.bucket)
		if b == nil {
			return fmt.Errorf("bucket %s ausente", s.bucket)
		}
		if b.Get([]byte(sessionKey)) == nil {
			return fmt.Errorf("chave %s ausente", sessionKey)
		}
		return b.Put([]byte(sessionKey), data)
	})
}
