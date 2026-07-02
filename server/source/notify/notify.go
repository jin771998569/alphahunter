// Package notify defines the notification abstraction for alphahunter
// (Phase G10.3).
//
// A Channel pushes a single Markdown message to one external system.
// A Manager routes Send() calls to all enabled channels in parallel.
//
// Coverage in G10.3:
//
//	wechat  — 企业微信 custom robot webhook (markdown msgtype)
//	feishu  — 飞书 custom robot webhook (interactive card with markdown)
//	mock    — records calls for tests / dev
//
// Future: telegram / discord / slack / email — each will be its own
// Channel implementation; the Manager needs no changes.
package notify

import (
	"context"
)

// Message is the unit sent to a Channel.
//
// Title is the heading (wechat renders as the first line; feishu as
// the card header). Content is markdown body. Mentions are @-mentions
// rendered as plain text in the body (wechat) or as a separate at
// block (feishu); for now we just append them to Content as text.
type Message struct {
	Title   string
	Content string // markdown
}

// Channel is the contract every notification target must satisfy.
type Channel interface {
	Name() string
	Send(ctx context.Context, msg Message) error
}