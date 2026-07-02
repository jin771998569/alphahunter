package initialize

import (
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/source/notify"
)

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