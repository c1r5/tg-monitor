package monitor

import (
	"context"

	"github.com/c1r5/tg-monitor/core/contracts"
	"github.com/c1r5/tg-monitor/core/model"
	"github.com/c1r5/tg-monitor/pkgs/module"
)

// Module syncs the session membership into chats.
type Module struct {
	store     contracts.ChatStore
	dialogs   contracts.DialogSource
	joiner    contracts.Joiner
	history   contracts.HistorySource
	publisher contracts.Publisher
}

// NewModule builds the monitor. Missing required options panic at construction.
func NewModule(opts module.ModuleOptions) *Module {
	if err := opts.Require(module.FieldStore, module.FieldDialogs, module.FieldJoiner, module.FieldHistory, module.FieldPublisher); err != nil {
		panic(err)
	}
	return &Module{
		store:     opts.Store,
		dialogs:   opts.Dialogs,
		joiner:    opts.Joiner,
		history:   opts.History,
		publisher: opts.Publisher,
	}
}

// Run records the current dialogs and marks missing active chats as left.
// The round counts published messages dated in the 30s before now.
func (m *Module) Run(ctx context.Context, now int64) (Round, error) {
	list, err := m.dialogs.Dialogs(ctx)
	if err != nil {
		return Round{}, err
	}
	var members []model.Peer
	for _, peer := range list {
		if peer.Type != model.PeerChannel && peer.Type != model.PeerChat {
			continue
		}
		if _, err := m.store.UpsertMember(ctx, peer, now); err != nil {
			return Round{}, err
		}
		members = append(members, peer)
	}
	if err := m.store.MarkMissingLeft(ctx, members, now); err != nil {
		return Round{}, err
	}
	if err := m.joinPending(ctx, now); err != nil {
		return Round{}, err
	}
	return m.publishNew(ctx, now)
}

func (m *Module) publishNew(ctx context.Context, now int64) (Round, error) {
	var round Round
	rows, err := m.store.ListActive(ctx)
	if err != nil {
		return round, err
	}
	for _, chat := range rows {
		baseline := chat.LastCheckedAt == nil
		page, err := m.history.After(ctx, chat, chat.LastMessageID, baseline)
		if err != nil {
			return round, err
		}
		if baseline {
			if err := m.store.SaveWatermark(ctx, chat.ID, page.NewestID, page.NewestAt, now, ""); err != nil {
				return round, err
			}
			continue
		}
		round.Sampled = true
		lastID := chat.LastMessageID
		var lastAt int64
		if chat.LastMessageAt != nil {
			lastAt = *chat.LastMessageAt
		}
		failed := false
		for _, msg := range page.Messages {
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
			if err := m.publisher.Publish(ctx, body); err != nil {
				if err := m.store.SaveWatermark(ctx, chat.ID, lastID, lastAt, now, err.Error()); err != nil {
					return round, err
				}
				failed = true
				break
			}
			if msg.Date >= now-recentWindow {
				round.Recent++
			}
			lastID = msg.ID
			lastAt = msg.Date
		}
		if failed {
			continue
		}
		if err := m.store.SaveWatermark(ctx, chat.ID, lastID, lastAt, now, ""); err != nil {
			return round, err
		}
	}
	return round, nil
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
