package rpc

import (
	"context"
	"strings"
	"unicode"
)

type viaKey struct{}

// maxVia keeps a label in the audit trail short.
const maxVia = 64

func withVia(ctx context.Context, via string) context.Context {
	return context.WithValue(ctx, viaKey{}, clean(via))
}

// Actor names who asked for a request in the audit trail: "cli", or
// "cli/<via>" when the request came through a tool such as hero mcp.
func Actor(ctx context.Context) string {
	if via, _ := ctx.Value(viaKey{}).(string); via != "" {
		return "cli/" + via
	}
	return "cli"
}

// clean keeps a client-chosen label printable and short, so it cannot
// forge lines in logs or the audit trail.
func clean(via string) string {
	via = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, via)
	if len(via) > maxVia {
		via = via[:maxVia]
	}
	return strings.TrimSpace(via)
}
