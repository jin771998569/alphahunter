package akshare

import (
	"context"
	"time"

	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// Source 通过直接调用东方财富 / 新浪 / 财联社 HTTP 接口实现
// alphahunter/source.Source 接口，对应 Python akshare SDK 封装的公开接口。
//
// G4.1 已覆盖：
//   - FetchStockList    (stock.go)      — A 股股票目录
//   - FetchKlineDaily   (kline.go)      — 前复权日线行情
//   - FetchKline30M     (kline.go)      — 30 分钟分时行情
//   - FetchQuoteRealtime(quote.go)      — 批量实时快照
//   - FetchIndexList    (index.go)      — 沪深指数目录
//   - FetchIndustryList (industry.go)   — 申万一级行业
//
// G17.1 已覆盖：
//   - FetchTopList      (stock_lhb.go)   — 龙虎榜日快照
//   - FetchZtPool       (stock_zt_pool.go) — 涨停板日快照
//
// FetchFinancialBalance、FetchFinancialCashflow 和 FetchFinancialIncome
// 在 financial.go 中实现；财务指标方法仍由 Manager 路由到 BaoStock。
type Source struct {
	client *Client
	log    *zap.Logger
}

// 编译期检查 Source 是否完整实现 source.Source 接口。
var _ source.Source = (*Source)(nil)

// New 创建 AkShare 数据源，log 可以为 nil（此时使用空日志器）。
func New(cfg ClientConfig, log *zap.Logger) *Source {
	return &Source{
		client: NewClient(cfg, log),
		log:    log,
	}
}

// Name 返回 Source 接口要求的数据源名称。
func (s *Source) Name() string { return "akshare" }

// HealthCheck 使用小页股票列表请求执行低成本连通性检查。
func (s *Source) HealthCheck(ctx context.Context) error {
	_, err := s.client.Get(ctx, stockListPath(1, 1))
	return err
}

// ---- 行情 Fetch*（按领域拆分在各文件中实现）----

// FetchStockList     在 stock.go 中实现。
// FetchKlineDaily    在 kline.go 中实现。
// FetchKline30M      在 kline.go 中实现。
// FetchQuoteRealtime 在 quote.go 中实现。
// FetchIndexList     在 index.go 中实现。
// FetchIndustryList  在 industry.go 中实现。

// ---- 财务 Fetch* ----
//
// 三大报表使用免费公开接口；财务指标暂由 BaoStock 提供，
// 上层调用应通过 source.Manager 使用免费数据源回退链。

// FetchFinancialIndicator 当前未由 Go AkShare 客户端实现。
func (s *Source) FetchFinancialIndicator(ctx context.Context, tsCode string, period time.Time) (out []model.FinancialIndicator, err error) {
	return nil, source.Wrap("FetchFinancialIndicator", source.ErrNotImplemented)
}

// ---- G17.1: 短线快讯 ----

// FetchTopList 在 stock_lhb.go（G17.1）中实现。
// FetchZtPool 在 stock_zt_pool.go（G17.2a）中实现。
// 方法声明与接口解析逻辑放在同一领域文件中，文件顶部的
// `var _ source.Source = (*Source)(nil)` 会在编译期检查接口是否完整。

// ---- G18.1：盘口 ----

// FetchDepth 在 depth.go（G18.1）中实现。
// FetchLargeOrder 在 large_order.go（G18.1）中实现。
// 与上面的 G17.1 一样，接口方法和对应解析逻辑按领域就近放置。
