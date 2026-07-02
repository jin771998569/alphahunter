package initialize

import (
	"strconv"

	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/source/notify"
)

// atoiOrZero parses s as int; empty / bad → 0 (callers fall back to
// their own defaults).
func atoiOrZero(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

// InitNotify wires the notify Manager (Phase G10.3). Walks config
// channels; enabled+URL channels are constructed, others skipped.
// Returns nil when no channels are usable (push is silently disabled —
// daily_analysis will log a warning but still run + persist).
func InitNotify() *notify.Manager {
	var channels []notify.Channel
	for _, c := range global.AH_CONFIG.Notify.Channels {
		if !c.Enabled {
			continue
		}
		if c.WebhookURL == "" {
			global.AH_LOG.Warn("notify channel skipped (empty webhook_url)",
				zap.String("name", c.Name),
				zap.String("type", c.Type),
			)
			continue
		}
		var (
			ch  notify.Channel
			err error
		)
		switch c.Type {
		case "wechat":
			ch, err = notify.NewWeChat(notify.WeChatConfig{Name: c.Name, WebhookURL: c.WebhookURL})
		case "feishu":
			ch, err = notify.NewFeishu(notify.FeishuConfig{Name: c.Name, WebhookURL: c.WebhookURL})
		case "telegram":
			// BotToken + ChatID are read from config.extra (the
			// generic webhook_url field is unused for telegram; we
			// pull bot_token + chat_id from the same config block).
			// For simplicity, store both in the NotifyChannel struct
			// — see config.LLM-equivalent below.
			ch, err = notify.NewTelegram(notify.TelegramConfig{
				Name:     c.Name,
				BotToken: c.Extra["bot_token"],
				ChatID:   c.Extra["chat_id"],
			})
		case "discord":
			ch, err = notify.NewDiscord(notify.DiscordConfig{Name: c.Name, WebhookURL: c.WebhookURL})
		case "slack":
			ch, err = notify.NewSlack(notify.SlackConfig{
				Name: c.Name, WebhookURL: c.WebhookURL, Channel: c.Extra["channel"],
			})
		case "email":
			ch, err = notify.NewEmail(notify.EmailConfig{
				Name:     c.Name,
				Host:     c.Extra["smtp_host"],
				Port:     atoiOrZero(c.Extra["smtp_port"]),
				User:     c.Extra["smtp_user"],
				Password: c.Extra["smtp_password"],
				From:     c.Extra["from"],
				To:       c.Extra["to"],
			})
		default:
			global.AH_LOG.Warn("notify channel skipped (unknown type)",
				zap.String("name", c.Name),
				zap.String("type", c.Type),
			)
			continue
		}
		if err != nil {
			global.AH_LOG.Warn("notify channel init failed",
				zap.String("name", c.Name),
				zap.Error(err),
			)
			continue
		}
		channels = append(channels, ch)
	}
	mgr := notify.NewManager(channels, global.AH_LOG)
	global.AH_NOTIFY_MGR = mgr
	return mgr
}