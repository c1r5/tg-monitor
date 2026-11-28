package monitor

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/c1r5/tg-monitor/core/model"
)

var (
	atUser   = regexp.MustCompile(`^@([A-Za-z][A-Za-z0-9_]{3,31})$`)
	joinchat = regexp.MustCompile(`(?i)^(?:https?://)?t\.me/joinchat/([A-Za-z0-9_-]+)/?$`)
	plusHash = regexp.MustCompile(`(?i)^(?:https?://)?t\.me/\+([A-Za-z0-9_-]+)/?$`)
	userURL  = regexp.MustCompile(`(?i)^(?:https?://)?t\.me/([A-Za-z][A-Za-z0-9_]{3,31})/?$`)
)

// ParseLink accepts @user, t.me/user, t.me/+hash, and t.me/joinchat/hash.
func ParseLink(raw string) (model.Link, error) {
	raw = strings.TrimSpace(raw)
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i]
	}
	raw = strings.TrimSpace(raw)
	if m := atUser.FindStringSubmatch(raw); m != nil {
		return model.Link{Raw: raw, Username: m[1]}, nil
	}
	if m := joinchat.FindStringSubmatch(raw); m != nil {
		return model.Link{Raw: raw, Hash: m[1]}, nil
	}
	if m := plusHash.FindStringSubmatch(raw); m != nil {
		return model.Link{Raw: raw, Hash: m[1]}, nil
	}
	if m := userURL.FindStringSubmatch(raw); m != nil {
		return model.Link{Raw: raw, Username: m[1]}, nil
	}
	return model.Link{}, fmt.Errorf("link inválido")
}
