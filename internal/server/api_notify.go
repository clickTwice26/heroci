package server

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/notify"
	"github.com/clickTwice26/heroci/internal/store"
)

// NotifyChannel is one entry of the reply to "notify.list".
type NotifyChannel struct {
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	Events []string `json:"events,omitempty"` // empty: all
	Repos  []string `json:"repos,omitempty"`  // empty: all
	store.ChannelStatus
}

// NotifyTestParams is the parameter of "notify.test".
type NotifyTestParams struct {
	Channel string `json:"channel"`
}

func (a *api) handleNotify(ctx context.Context, method string, params json.RawMessage) (any, bool, error) {
	switch method {
	case "notify.list":
		list, err := a.notifyChannels(ctx)
		return list, true, err
	case "notify.test":
		var p NotifyTestParams
		if err := decode(params, &p); err != nil {
			return nil, true, err
		}
		return nil, true, a.notifyTest(ctx, p.Channel)
	}
	return nil, false, nil
}

func (a *api) notifyChannels(ctx context.Context) ([]NotifyChannel, error) {
	list := []NotifyChannel{}
	for _, name := range slices.Sorted(maps.Keys(a.cfg.Notify)) {
		status, err := a.db.ChannelStatus(ctx, name)
		if err != nil {
			return nil, err
		}
		n := a.cfg.Notify[name]
		list = append(list, NotifyChannel{Name: name, Type: n.Type, Events: n.Events, Repos: n.Repos, ChannelStatus: status})
	}
	return list, nil
}

// notifyTest sends a test message now, without the outbox, so the caller
// sees at once what the service answers.
func (a *api) notifyTest(ctx context.Context, name string) error {
	n, ok := a.cfg.Notify[name]
	if !ok {
		return errcode.New(errcode.Notify, "no channel %q under notify: in server.yml", name)
	}
	if err := n.channel.Send(ctx, notify.TestEvent(time.Now())); err != nil {
		return errcode.Wrap(errcode.Notify, err, "send to %s", name)
	}
	return nil
}
