package monitor

import (
	"context"
	"sync"

	"github.com/c1r5/tg-monitor/core/contracts"
	"github.com/c1r5/tg-monitor/core/model"
	"github.com/c1r5/tg-monitor/pkgs/module"
)

// Module syncs the session membership into chats.
type Module struct {
	store      contracts.ChatStore
	dialogs    contracts.DialogSource
	joiner     contracts.Joiner
	history    contracts.HistorySource
	publisher  contracts.Publisher
	withImages bool
	images     contracts.ImageRegistry
	mu         sync.Mutex
}

// NewModule builds the monitor. Missing required options panic at construction.
func NewModule(opts module.ModuleOptions) *Module {
	fields := []module.Field{module.FieldStore, module.FieldDialogs, module.FieldJoiner, module.FieldHistory, module.FieldPublisher}
	if opts.WithImages {
		fields = append(fields, module.FieldImages)
	}
	if err := opts.Require(fields...); err != nil {
		panic(err)
	}
	return &Module{
		store:      opts.Store,
		dialogs:    opts.Dialogs,
		joiner:     opts.Joiner,
		history:    opts.History,
		publisher:  opts.Publisher,
		withImages: opts.WithImages,
		images:     opts.Images,
	}
}

// Run records the current dialogs and marks missing active chats as left.
// Chats without a watermark store the current top id and publish nothing.
func (m *Module) Run(ctx context.Context, now int64) error {
	list, err := m.dialogs.Dialogs(ctx)
	if err != nil {
		return err
	}
	var members []model.Peer
	for _, peer := range list {
		if peer.Type != model.PeerChannel && peer.Type != model.PeerChat {
			continue
		}
		if _, err := m.store.UpsertMember(ctx, peer, now); err != nil {
			return err
		}
		members = append(members, peer)
	}
	if err := m.store.MarkMissingLeft(ctx, members, now); err != nil {
		return err
	}
	if err := m.joinPending(ctx, now); err != nil {
		return err
	}
	return m.baselineActive(ctx, now)
}

func (m *Module) baselineActive(ctx context.Context, now int64) error {
	rows, err := m.store.ListActive(ctx)
	if err != nil {
		return err
	}
	for _, chat := range rows {
		if err := m.baseline(ctx, chat.ID, now); err != nil {
			return err
		}
	}
	return nil
}

// Live publishes one message that arrived on the open connection.
// A chat that already has a watermark ignores an id at or below it.
// An unknown channel or basic group is inserted and this message is published.
func (m *Module) Live(ctx context.Context, peer model.Peer, msg model.HistoryMessage, now int64) error {
	if peer.Type != model.PeerChannel && peer.Type != model.PeerChat {
		return nil
	}
	if msg.ID <= 0 {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	chat, found, err := m.store.FindPeer(ctx, peer.Type, peer.ID)
	if err != nil {
		return err
	}
	if !found {
		chat, err = m.store.UpsertMember(ctx, peer, now)
		if err != nil {
			return err
		}
	} else if chat.LastCheckedAt == nil || msg.ID <= chat.LastMessageID {
		return nil
	}
	return m.publishOne(ctx, chat, msg, now)
}

// CatchUp publishes messages newer than the watermark after a channel gap.
// A channel without a watermark is left for the member sync.
func (m *Module) CatchUp(ctx context.Context, channelID, now int64) error {
	m.mu.Lock()
	chat, found, err := m.store.FindPeer(ctx, model.PeerChannel, channelID)
	if err != nil || !found || chat.LastCheckedAt == nil {
		m.mu.Unlock()
		return err
	}
	m.mu.Unlock()

	page, err := m.history.After(ctx, chat, chat.LastMessageID, false)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	chat, err = m.store.Get(ctx, chat.ID)
	if err != nil {
		return err
	}
	for _, msg := range page.Messages {
		if msg.ID <= chat.LastMessageID {
			continue
		}
		if err := m.publishOne(ctx, chat, msg, now); err != nil {
			return err
		}
		chat, err = m.store.Get(ctx, chat.ID)
		if err != nil {
			return err
		}
		if chat.LastError != "" {
			return nil
		}
	}
	return nil
}

func (m *Module) baseline(ctx context.Context, id, now int64) error {
	m.mu.Lock()
	chat, err := m.store.Get(ctx, id)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	if chat.LastCheckedAt != nil {
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()

	page, err := m.history.After(ctx, chat, chat.LastMessageID, true)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	chat, err = m.store.Get(ctx, id)
	if err != nil {
		return err
	}
	if chat.LastCheckedAt != nil {
		return nil
	}
	return m.store.SaveWatermark(ctx, chat.ID, page.NewestID, page.NewestAt, now, "")
}

func (m *Module) publishOne(ctx context.Context, chat model.Chat, msg model.HistoryMessage, now int64) error {
	if chat.PeerID == nil {
		return nil
	}
	body := model.Published{
		MessageID:     msg.ID,
		Date:          msg.Date,
		Text:          msg.Text,
		HasAttachment: msg.HasAttachment,
		PeerID:        *chat.PeerID,
		PeerType:      chat.PeerType,
		Title:         chat.Title,
		Username:      chat.Username,
	}
	if m.withImages && msg.Image != nil {
		id, err := m.images.Save(ctx, chat.PeerType, *chat.PeerID, msg.ID, now)
		if err != nil {
			return m.failWatermark(ctx, chat, now, err)
		}
		body.Image = &model.PublishedImage{
			Path:   "/images/" + id,
			Mime:   msg.Image.MimeType,
			Width:  msg.Image.Width,
			Height: msg.Image.Height,
			Size:   msg.Image.Size,
			Name:   msg.Image.FileName,
		}
	}
	if err := m.publisher.Publish(ctx, body); err != nil {
		return m.failWatermark(ctx, chat, now, err)
	}
	return m.store.SaveWatermark(ctx, chat.ID, msg.ID, msg.Date, now, "")
}

// failWatermark records the failure without advancing the watermark, so the
// message is retried on the next round.
func (m *Module) failWatermark(ctx context.Context, chat model.Chat, now int64, cause error) error {
	var lastAt int64
	if chat.LastMessageAt != nil {
		lastAt = *chat.LastMessageAt
	}
	if saveErr := m.store.SaveWatermark(ctx, chat.ID, chat.LastMessageID, lastAt, now, cause.Error()); saveErr != nil {
		return saveErr
	}
	return nil
}

func (m *Module) joinPending(ctx context.Context, now int64) error {
	rows, err := m.store.ListPending(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		link, err := ParseLink(row.Link)
		if err != nil {
			if err := m.store.MarkFailed(ctx, row.ID, err.Error(), now); err != nil {
				return err
			}
			continue
		}
		peer, about, err := m.joiner.Join(ctx, link)
		if err != nil {
			if err := m.store.MarkFailed(ctx, row.ID, err.Error(), now); err != nil {
				return err
			}
			continue
		}
		if err := m.store.SaveJoined(ctx, row.ID, peer, about, now); err != nil {
			return err
		}
	}
	return nil
}
