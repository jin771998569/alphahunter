package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/global"
	"alphahunter/model"
	"alphahunter/service"
	"alphahunter/source/notify"
)

// DailyAnalysis runs the AI decision dashboard over a configured stock
// list and pushes the result to all enabled notify channels.
//
// Scheduling: configured in config.yaml under scheduler.jobs (Phase
// G10.3 default spec: weekdays 18:00 Asia/Shanghai). At runtime the
// scheduler invokes DailyAnalysis(svc, mgr, db, log).
//
// Watchlist: a comma-separated list under config.daily_analysis.stocks.
// Each code is analyzed once per run; results are persisted (status
// pending → running → success/failed) and on success the dashboard is
// pushed to WeCom / Feishu / etc.
//
// Records-affected semantics: returns the count of stocks that were
// attempted (success + failure), so a successful cron tick with 5
// stocks analyzed returns 5 regardless of how many individual calls
// errored (those are visible in their AnalysisReport.ErrMessage).
func DailyAnalysis(
	svc *service.AnalysisService,
	mgr *notify.Manager,
	db *gorm.DB,
	log *zap.Logger,
) func() (int, error) {
	return func() (int, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()

		codes := dailyAnalysisStocks()
		if len(codes) == 0 {
			log.Warn("daily_analysis: empty stock list, nothing to do")
			return 0, nil
		}
		log.Info("daily_analysis: starting", zap.Int("count", len(codes)))

		successCount := 0
		for _, code := range codes {
			code = strings.TrimSpace(code)
			if code == "" {
				continue
			}
			report, err := svc.Analyze(ctx, service.AnalyzeRequest{
				TSCode: code,
				AsOf:   time.Now(),
			})
			if err != nil {
				log.Warn("daily_analysis: analyze failed",
					zap.String("ts_code", code),
					zap.Error(err),
				)
				continue
			}
			if report.Status != model.AnalysisStatusSuccess {
				log.Info("daily_analysis: not pushing (status not success)",
					zap.String("ts_code", code),
					zap.String("status", report.Status),
				)
				continue
			}
			successCount++
			// Build dashboard markdown + push.
			msg := formatDashboardMessage(*report)
			if err := mgr.Send(ctx, msg); err != nil {
				log.Warn("daily_analysis: notify send failed",
					zap.String("ts_code", code),
					zap.Error(err),
				)
			}
		}
		log.Info("daily_analysis: done",
			zap.Int("total", len(codes)),
			zap.Int("success", successCount),
		)
		return len(codes), nil
	}
}

// dailyAnalysisStocks reads config at call time (not init time) so a
// config-local.yaml override takes effect on next cron tick without
// restart.
func dailyAnalysisStocks() []string {
	raw := global.AH_CONFIG.DailyAnalysis.Stocks
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// formatDashboardMessage turns a successful AnalysisReport into the
// "决策仪表盘" markdown block that goes to WeCom / Feishu.
func formatDashboardMessage(r model.AnalysisReport) notify.Message {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# 🎯 决策仪表盘 · %s\n\n", r.AsOf.Format("2006-01-02"))
	fmt.Fprintf(&sb, "**%s** · 评分 **%d** · %s · %s · 置信度 %.2f\n\n",
		r.TSCode, r.Score, labelFor(r.Action), labelFor(r.Trend), confOf(r.Confidence))
	if r.Dashboard != "" {
		// We deliberately do NOT inline the full dashboard JSON into
		// the push (too noisy for chat). Operators open the report in
		// the frontend for the full payload. Summary line below.
		var dash model.DecisionDashboard
		if err := json.Unmarshal([]byte(r.Dashboard), &dash); err == nil && dash.Summary != "" {
			fmt.Fprintf(&sb, "> %s\n\n", dash.Summary)
			if len(dash.Risks) > 0 {
				sb.WriteString("**⚠️ 风险**\n")
				for _, rk := range dash.Risks {
					fmt.Fprintf(&sb, "- %s\n", rk.Title)
				}
				sb.WriteString("\n")
			}
			if len(dash.Catalysts) > 0 {
				sb.WriteString("**✨ 催化**\n")
				for _, c := range dash.Catalysts {
					fmt.Fprintf(&sb, "- %s\n", c.Title)
				}
				sb.WriteString("\n")
			}
		}
	}
	fmt.Fprintf(&sb, "<sub>model=%s · provider=%s · latency=%dms · tokens=%d+%d</sub>",
		r.Model, r.Provider, r.LatencyMs, r.PromptTokens, r.OutputTokens)
	return notify.Message{
		Title:   fmt.Sprintf("alphahunter · %s", r.TSCode),
		Content: sb.String(),
	}
}

func labelFor(en string) string {
	switch en {
	case model.ActionBuy:
		return "🟢 买入"
	case model.ActionSell:
		return "🔴 卖出"
	case model.ActionHold:
		return "🟡 持有"
	case model.ActionWatch:
		return "👀 关注"
	case model.ActionSkip:
		return "⚪ 跳过"
	case model.TrendBull:
		return "看多"
	case model.TrendBear:
		return "看空"
	case model.TrendSideways:
		return "震荡"
	}
	return en
}

func confOf(c decimal.NullDecimal) float64 {
	if !c.Valid {
		return 0
	}
	return c.Decimal.InexactFloat64()
}