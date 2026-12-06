// Package images serves the image attached to a Telegram message through an
// opaque id, streaming the bytes from the ImageSource without touching disk.
package images

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/c1r5/tg-monitor/core/contracts"
	"github.com/c1r5/tg-monitor/core/model"
)

var _ http.Handler = (*Server)(nil)

const (
	defaultAddr = ":8099"

	// A year of caching: the bytes behind an id never change while the row lives.
	cacheControl = "public, max-age=31536000, immutable"

	readHeaderTimeout = 10 * time.Second
	readTimeout       = 30 * time.Second
	// A large image from Telegram can take minutes to stream.
	writeTimeout  = 5 * time.Minute
	idleTimeout   = 60 * time.Second
	shutdownLimit = 10 * time.Second
)

// Options carries the dependencies of the image server.
type Options struct {
	Addr     string
	Source   contracts.ImageSource
	Registry contracts.ImageRegistry
	Chats    contracts.PeerFinder
	Logger   *slog.Logger
}

func (o Options) validate() error {
	switch {
	case o.Source == nil:
		return fmt.Errorf("servidor de imagens sem fonte")
	case o.Registry == nil:
		return fmt.Errorf("servidor de imagens sem registro")
	case o.Chats == nil:
		return fmt.Errorf("servidor de imagens sem store de chats")
	}
	return nil
}

// Server serves GET and HEAD on /images/{id} plus GET /healthz.
type Server struct {
	source   contracts.ImageSource
	registry contracts.ImageRegistry
	chats    contracts.PeerFinder
	log      *slog.Logger
	handler  http.Handler

	addr string
	mu   sync.RWMutex
}

// New builds the server. Missing required options panic at construction.
func New(opts Options) *Server {
	if err := opts.validate(); err != nil {
		panic(err)
	}
	addr := opts.Addr
	if addr == "" {
		addr = defaultAddr
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		source:   opts.Source,
		registry: opts.Registry,
		chats:    opts.Chats,
		log:      logger,
		addr:     addr,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /images/{id}", s.serveImage)
	mux.HandleFunc("HEAD /images/{id}", s.serveHead)
	mux.HandleFunc("GET /healthz", s.health)
	s.handler = mux
	return s
}

// Addr returns the configured address before Run and the bound one after it.
func (s *Server) Addr() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.addr
}

// ServeHTTP serves one request from the routes built by New.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	_, _ = io.WriteString(w, "ok\n")
}

func (s *Server) serveImage(w http.ResponseWriter, r *http.Request) {
	id, chat, messageID, ok := s.target(w, r)
	if !ok {
		return
	}
	image, body, err := s.source.Open(r.Context(), chat, messageID)
	if err != nil {
		s.writeSourceError(w, id, err)
		return
	}
	if body == nil {
		s.log.Error("servir imagem", "id", id, "erro", "corpo nulo")
		http.Error(w, "falha ao baixar a imagem", http.StatusBadGateway)
		return
	}
	// Close comes last, so it also runs after a successful copy and releases the
	// download goroutine.
	defer func() {
		if err := body.Close(); err != nil {
			s.log.Error("fechar imagem", "id", id, "erro", err)
		}
	}()

	s.setHeaders(w, id, image)
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, body); err != nil {
		if r.Context().Err() != nil || errors.Is(err, context.Canceled) {
			return
		}
		s.log.Error("copiar imagem", "id", id, "erro", err)
	}
}

func (s *Server) serveHead(w http.ResponseWriter, r *http.Request) {
	id, chat, messageID, ok := s.target(w, r)
	if !ok {
		return
	}
	image, err := s.source.Metadata(r.Context(), chat, messageID)
	if err != nil {
		s.writeSourceError(w, id, err)
		return
	}
	s.setHeaders(w, id, image)
	w.WriteHeader(http.StatusOK)
}

// target resolves the id to its chat and message. It writes the 400 or 404
// response and reports false when the request has no image behind it.
func (s *Server) target(w http.ResponseWriter, r *http.Request) (string, model.Chat, int64, bool) {
	value := r.PathValue("id")
	id, ok := model.CanonicalImageID(value)
	if !ok {
		http.Error(w, "id de imagem inválido", http.StatusBadRequest)
		return "", model.Chat{}, 0, false
	}
	peerType, peerID, messageID, found, err := s.registry.Resolve(r.Context(), id)
	if err != nil {
		s.log.Error("resolver imagem", "id", id, "erro", err)
		http.Error(w, "falha ao resolver a imagem", http.StatusInternalServerError)
		return "", model.Chat{}, 0, false
	}
	if !found {
		http.Error(w, "imagem não encontrada", http.StatusNotFound)
		return "", model.Chat{}, 0, false
	}
	chat, found, err := s.chats.FindPeer(r.Context(), peerType, peerID)
	if err != nil {
		s.log.Error("buscar chat da imagem", "id", id, "erro", err)
		http.Error(w, "falha ao resolver a imagem", http.StatusInternalServerError)
		return "", model.Chat{}, 0, false
	}
	if !found {
		http.Error(w, "chat da imagem não encontrado", http.StatusNotFound)
		return "", model.Chat{}, 0, false
	}
	// The registry is the source of truth for the origin; the chat row adds the
	// access hash the download needs.
	chat.PeerType = peerType
	chat.PeerID = &peerID
	return id, chat, messageID, true
}

func (s *Server) setHeaders(w http.ResponseWriter, id string, image model.Image) {
	header := w.Header()
	mime := image.MimeType
	if mime == "" {
		mime = "application/octet-stream"
	}
	header.Set("Content-Type", mime)
	if image.Size > 0 {
		header.Set("Content-Length", strconv.FormatInt(image.Size, 10))
	}
	header.Set("ETag", `"`+id+`"`)
	header.Set("Cache-Control", cacheControl)
}

// writeSourceError maps a failure of the source to a status. A client that
// disconnected is not an error and gets no response.
func (s *Server) writeSourceError(w http.ResponseWriter, id string, err error) {
	switch {
	case errors.Is(err, context.Canceled):
		return
	case errors.Is(err, model.ErrNoImage):
		http.Error(w, "mensagem sem imagem", http.StatusNotFound)
	case errors.Is(err, model.ErrMessageGone):
		http.Error(w, "mensagem não encontrada", http.StatusNotFound)
	default:
		s.log.Error("baixar imagem", "id", id, "erro", err)
		http.Error(w, "falha ao baixar a imagem", http.StatusBadGateway)
	}
}

// Run listens until ctx is cancelled and then shuts the server down. A clean
// cancellation returns nil: the caller stopped the process, nothing failed.
func (s *Server) Run(ctx context.Context) error {
	addr := s.Addr()
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("ouvir em %s: %w", addr, err)
	}
	s.mu.Lock()
	s.addr = listener.Addr().String()
	s.mu.Unlock()
	s.log.Info("servidor de imagens", "endereço", s.Addr())

	server := &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownLimit)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("encerrar servidor de imagens: %w", err)
		}
		<-served
		return nil
	case err := <-served:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
