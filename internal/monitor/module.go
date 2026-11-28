package monitor

import (
	"context"

	"github.com/c1r5/tg-monitor/core/contracts"
	"github.com/c1r5/tg-monitor/core/model"
	"github.com/c1r5/tg-monitor/pkgs/module"
)

// Module syncs the session membership into chats.
type Module struct {
	store   contracts.ChatStore
	dialogs contracts.DialogSource
	joiner  contracts.Joiner
}

// NewModule builds the monitor. Missing required options panic at construction.
func NewModule(opts module.ModuleOptions) *Module {
	if err := opts.Require(module.FieldStore, module.FieldDialogs, module.FieldJoiner); err != nil {
		panic(err)
	}
	return &Module{store: opts.Store, dialogs: opts.Dialogs, joiner: opts.Joiner}
}

// Run records the current dialogs and marks missing active chats as left.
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
	return m.joinPending(ctx, now)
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
