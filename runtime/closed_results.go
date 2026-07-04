package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"

	"github.com/QTTQ/nano-masterai/auction"
	"github.com/QTTQ/nano-masterai/trade"
)

// ClosedResultDashboardPreset 表示统一关闭结果标签治理的轻量预设主题。
// 它让后台可以直接进入常用治理窗口，而不必每次都手工拼 auditTag、状态和分页条件。
type ClosedResultDashboardPreset string

const (
	// ClosedResultDashboardPresetDefault 表示默认关闭结果主题，不额外附加标签过滤。
	ClosedResultDashboardPresetDefault ClosedResultDashboardPreset = "default"
	// ClosedResultDashboardPresetManualReview 表示人工复核主题。
	ClosedResultDashboardPresetManualReview ClosedResultDashboardPreset = "manual_review"
	// ClosedResultDashboardPresetNeedsCompensation 表示需补偿主题。
	ClosedResultDashboardPresetNeedsCompensation ClosedResultDashboardPreset = "needs_compensation"
)

// ClosedResultAuditTagBatchPreset 表示关闭结果标签批量治理预设动作。
// 当前预设聚焦高频追加标签动作，避免后台每次都显式拼接标签数组。
type ClosedResultAuditTagBatchPreset string

const (
	// ClosedResultAuditTagBatchPresetManualReview 表示批量追加人工复核标签。
	ClosedResultAuditTagBatchPresetManualReview ClosedResultAuditTagBatchPreset = "manual_review"
	// ClosedResultAuditTagBatchPresetNeedsCompensation 表示批量追加需补偿标签。
	ClosedResultAuditTagBatchPresetNeedsCompensation ClosedResultAuditTagBatchPreset = "needs_compensation"
	// ClosedResultAuditTagBatchPresetTaxed 表示批量追加已税费处理标签。
	ClosedResultAuditTagBatchPresetTaxed ClosedResultAuditTagBatchPreset = "taxed"
)

// ClosedResultDashboardTagCount 表示一条标签主题计数。
// 它用于统一关闭结果画像摘要里输出稳定排序后的主要治理主题。
type ClosedResultDashboardTagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// ClosedResultTagBatchActionMode 表示一类关闭结果批量治理动作方向。
// 它显式区分“批量追加标签”和“批量移除标签”，方便画像层稳定排序和聚合。
type ClosedResultTagBatchActionMode string

const (
	// ClosedResultTagBatchActionModeAdd 表示批量追加标签动作。
	ClosedResultTagBatchActionModeAdd ClosedResultTagBatchActionMode = "add"
	// ClosedResultTagBatchActionModeRemove 表示批量移除标签动作。
	ClosedResultTagBatchActionModeRemove ClosedResultTagBatchActionMode = "remove"
)

// ClosedResultTagBatchActionCount 表示一条批量治理动作统计。
// Count 表示该动作累计影响到的关闭结果数量，而不是仅统计调用次数。
type ClosedResultTagBatchActionCount struct {
	Mode  ClosedResultTagBatchActionMode `json:"mode"`
	Tag   string                         `json:"tag"`
	Count int                            `json:"count"`
}

// ClosedResultTagBatchAlertTheme 表示一条关闭结果批量治理预警主题。
// 它让后台可以直接消费稳定标签，而不必每次自行解释画像字段。
type ClosedResultTagBatchAlertTheme string

const (
	// ClosedResultTagBatchAlertThemeManualReviewHotspot 表示人工复核动作成为当前热点。
	ClosedResultTagBatchAlertThemeManualReviewHotspot ClosedResultTagBatchAlertTheme = "manual_review_hotspot"
	// ClosedResultTagBatchAlertThemeNeedsCompensationHotspot 表示需补偿动作成为当前热点。
	ClosedResultTagBatchAlertThemeNeedsCompensationHotspot ClosedResultTagBatchAlertTheme = "needs_compensation_hotspot"
	// ClosedResultTagBatchAlertThemeTaxedHotspot 表示税费处理动作成为当前热点。
	ClosedResultTagBatchAlertThemeTaxedHotspot ClosedResultTagBatchAlertTheme = "taxed_hotspot"
	// ClosedResultTagBatchAlertThemeAddWave 表示当前治理以追加标签为主。
	ClosedResultTagBatchAlertThemeAddWave ClosedResultTagBatchAlertTheme = "add_wave"
	// ClosedResultTagBatchAlertThemeRemoveWave 表示当前治理以移除标签为主。
	ClosedResultTagBatchAlertThemeRemoveWave ClosedResultTagBatchAlertTheme = "remove_wave"
	// ClosedResultTagBatchAlertThemeTradePressure 表示交易轨道治理压力更高。
	ClosedResultTagBatchAlertThemeTradePressure ClosedResultTagBatchAlertTheme = "trade_pressure"
	// ClosedResultTagBatchAlertThemeAuctionPressure 表示拍卖轨道治理压力更高。
	ClosedResultTagBatchAlertThemeAuctionPressure ClosedResultTagBatchAlertTheme = "auction_pressure"
	// ClosedResultTagBatchAlertThemeBulkUpdateWave 表示当前治理命中量已经进入批量热点区间。
	ClosedResultTagBatchAlertThemeBulkUpdateWave ClosedResultTagBatchAlertTheme = "bulk_update_wave"
	// ClosedResultTagBatchAlertThemeTrendUpgraded 表示趋势窗口当前处于升温状态。
	ClosedResultTagBatchAlertThemeTrendUpgraded ClosedResultTagBatchAlertTheme = "trend_upgraded"
	// ClosedResultTagBatchAlertThemeTrendDowngraded 表示趋势窗口当前处于回落状态。
	ClosedResultTagBatchAlertThemeTrendDowngraded ClosedResultTagBatchAlertTheme = "trend_downgraded"
	// ClosedResultTagBatchAlertThemeTrendUnchanged 表示趋势窗口当前保持平稳。
	ClosedResultTagBatchAlertThemeTrendUnchanged ClosedResultTagBatchAlertTheme = "trend_unchanged"
)

// ClosedResultTagBatchTrendConclusion 表示一段批量治理趋势窗口的基础结论。
// 当前最小实现只区分升温、回落和持平，便于后台快速消费。
type ClosedResultTagBatchTrendConclusion string

const (
	// ClosedResultTagBatchTrendConclusionUnchanged 表示趋势窗口首尾未出现显著变化。
	ClosedResultTagBatchTrendConclusionUnchanged ClosedResultTagBatchTrendConclusion = "unchanged"
	// ClosedResultTagBatchTrendConclusionUpgraded 表示趋势窗口在持续升温。
	ClosedResultTagBatchTrendConclusionUpgraded ClosedResultTagBatchTrendConclusion = "upgraded"
	// ClosedResultTagBatchTrendConclusionDowngraded 表示趋势窗口在回落。
	ClosedResultTagBatchTrendConclusionDowngraded ClosedResultTagBatchTrendConclusion = "downgraded"
)

// ClosedResultTagBatchTrendRefreshConclusion 表示趋势窗口对比后的刷新建议结论。
// 它让轮询器和缓存层可以直接消费“是否需要刷新”这一层语义，而不必自行推导。
type ClosedResultTagBatchTrendRefreshConclusion string

const (
	// ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded 表示对比后无需刷新。
	ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded ClosedResultTagBatchTrendRefreshConclusion = "no_refresh_needed"
	// ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended 表示存在变化，建议刷新。
	ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended ClosedResultTagBatchTrendRefreshConclusion = "refresh_recommended"
	// ClosedResultTagBatchTrendRefreshConclusionRefreshRequired 表示趋势明显升级，应该立即刷新。
	ClosedResultTagBatchTrendRefreshConclusionRefreshRequired ClosedResultTagBatchTrendRefreshConclusion = "refresh_required"
)

// ClosedResultDashboardProfileSummary 表示统一关闭结果治理画像摘要。
// 它把总关闭结果量、主要治理标签和排序后的标签主题列表收敛到一个稳定载体里，方便运营直接消费。
type ClosedResultDashboardProfileSummary struct {
	GeneratedAt           time.Time                       `json:"generatedAt"`
	TotalClosedResults    int                             `json:"totalClosedResults"`
	DominantAuditTag      string                          `json:"dominantAuditTag"`
	DominantAuditTagCount int                             `json:"dominantAuditTagCount"`
	TopAuditTags          []ClosedResultDashboardTagCount `json:"topAuditTags"`
}

// MarshalJSON 固定统一关闭结果治理画像摘要的 JSON 契约。
// 这里保证主标签和主题数组在空路径下也稳定输出，方便画像面板和缓存层长期依赖。
func (summary ClosedResultDashboardProfileSummary) MarshalJSON() ([]byte, error) {
	type jsonSummary struct {
		GeneratedAt           time.Time                       `json:"generatedAt"`
		TotalClosedResults    int                             `json:"totalClosedResults"`
		DominantAuditTag      string                          `json:"dominantAuditTag"`
		DominantAuditTagCount int                             `json:"dominantAuditTagCount"`
		TopAuditTags          []ClosedResultDashboardTagCount `json:"topAuditTags"`
	}
	return json.Marshal(jsonSummary{
		GeneratedAt:           summary.GeneratedAt,
		TotalClosedResults:    summary.TotalClosedResults,
		DominantAuditTag:      summary.DominantAuditTag,
		DominantAuditTagCount: summary.DominantAuditTagCount,
		TopAuditTags:          cloneClosedResultDashboardTagCounts(summary.TopAuditTags),
	})
}

// ClosedResultTagBatchMutationSummary 表示一次关闭结果标签批量治理结果。
// 它用于让后台直接知道本次按窗口命中了多少交易/拍卖关闭结果，以及实际改动了哪些对象。
type ClosedResultTagBatchMutationSummary struct {
	GeneratedAt       time.Time `json:"generatedAt"`
	AddedTags         []string  `json:"addedTags"`
	RemovedTags       []string  `json:"removedTags"`
	TradeUpdated      int       `json:"tradeUpdated"`
	AuctionUpdated    int       `json:"auctionUpdated"`
	TotalUpdated      int       `json:"totalUpdated"`
	TradeSessionIDs   []string  `json:"tradeSessionIds"`
	AuctionListingIDs []string  `json:"auctionListingIds"`
}

// ClosedResultTagBatchProfileSummary 表示关闭结果批量治理画像摘要。
// 它把一组批量治理结果聚合成稳定画像，便于后台快速判断当前高频治理动作和轨道分布。
type ClosedResultTagBatchProfileSummary struct {
	GeneratedAt         time.Time                         `json:"generatedAt"`
	TotalMutations      int                               `json:"totalMutations"`
	TotalUpdated        int                               `json:"totalUpdated"`
	TradeUpdated        int                               `json:"tradeUpdated"`
	AuctionUpdated      int                               `json:"auctionUpdated"`
	DominantActionMode  ClosedResultTagBatchActionMode    `json:"dominantActionMode"`
	DominantActionTag   string                            `json:"dominantActionTag"`
	DominantActionCount int                               `json:"dominantActionCount"`
	TopActions          []ClosedResultTagBatchActionCount `json:"topActions"`
	AlertThemes         []ClosedResultTagBatchAlertTheme  `json:"alertThemes"`
}

// ClosedResultTagBatchTrendPoint 表示趋势窗口中的一个画像采样点。
// 它保留最小热点语义，便于后台直接画折线或列表。
type ClosedResultTagBatchTrendPoint struct {
	GeneratedAt         time.Time                        `json:"generatedAt"`
	TotalUpdated        int                              `json:"totalUpdated"`
	DominantActionMode  ClosedResultTagBatchActionMode   `json:"dominantActionMode"`
	DominantActionTag   string                           `json:"dominantActionTag"`
	DominantActionCount int                              `json:"dominantActionCount"`
	AlertThemes         []ClosedResultTagBatchAlertTheme `json:"alertThemes"`
}

// ClosedResultTagBatchTrendWindow 表示一段关闭结果批量治理趋势窗口。
// 它把连续治理画像压缩成一组稳定点和一个轻量结论，方便后台快速判断热度变化。
type ClosedResultTagBatchTrendWindow struct {
	GeneratedAt           time.Time                           `json:"generatedAt"`
	Version               string                              `json:"version"`
	TotalProfiles         int                                 `json:"totalProfiles"`
	BaselineTotalUpdated  int                                 `json:"baselineTotalUpdated"`
	LatestTotalUpdated    int                                 `json:"latestTotalUpdated"`
	BaselineDominantCount int                                 `json:"baselineDominantCount"`
	LatestDominantCount   int                                 `json:"latestDominantCount"`
	Conclusion            ClosedResultTagBatchTrendConclusion `json:"conclusion"`
	AlertThemes           []ClosedResultTagBatchAlertTheme    `json:"alertThemes"`
	Points                []ClosedResultTagBatchTrendPoint    `json:"points"`
}

// ClosedResultTagBatchTrendComparison 表示两段趋势窗口之间的轻量对比摘要。
// 它用于回答“是否变化”“是否需要刷新”“变化主要体现在哪些预警主题”。
type ClosedResultTagBatchTrendComparison struct {
	GeneratedAt              time.Time                                  `json:"generatedAt"`
	BeforeVersion            string                                     `json:"beforeVersion"`
	AfterVersion             string                                     `json:"afterVersion"`
	BeforeConclusion         ClosedResultTagBatchTrendConclusion        `json:"beforeConclusion"`
	AfterConclusion          ClosedResultTagBatchTrendConclusion        `json:"afterConclusion"`
	Changed                  bool                                       `json:"changed"`
	RefreshSuggested         bool                                       `json:"refreshSuggested"`
	Conclusion               ClosedResultTagBatchTrendRefreshConclusion `json:"conclusion"`
	LatestTotalUpdatedDelta  int                                        `json:"latestTotalUpdatedDelta"`
	LatestDominantCountDelta int                                        `json:"latestDominantCountDelta"`
	AddedAlertThemes         []ClosedResultTagBatchAlertTheme           `json:"addedAlertThemes"`
	RemovedAlertThemes       []ClosedResultTagBatchAlertTheme           `json:"removedAlertThemes"`
}

// ClosedResultTagBatchTrendDigest 表示趋势窗口对外消费的轻量摘要简表。
// 它让轮询器、缓存层和后台卡片可以只读取最新窗口结论与刷新建议，而不必再拉完整点序列。
type ClosedResultTagBatchTrendDigest struct {
	GeneratedAt         time.Time                                  `json:"generatedAt"`
	Version             string                                     `json:"version"`
	TrendConclusion     ClosedResultTagBatchTrendConclusion        `json:"trendConclusion"`
	RefreshConclusion   ClosedResultTagBatchTrendRefreshConclusion `json:"refreshConclusion"`
	LatestTotalUpdated  int                                        `json:"latestTotalUpdated"`
	LatestDominantCount int                                        `json:"latestDominantCount"`
	AlertThemes         []ClosedResultTagBatchAlertTheme           `json:"alertThemes"`
	AddedAlertThemes    []ClosedResultTagBatchAlertTheme           `json:"addedAlertThemes"`
	RemovedAlertThemes  []ClosedResultTagBatchAlertTheme           `json:"removedAlertThemes"`
}

// ClosedResultTagBatchTrendDigestWindowPair 表示一组用于生成趋势摘要简表的窗口对。
// 它把前后两个窗口放进同一个载体里，便于后台批量生成趋势卡片列表。
type ClosedResultTagBatchTrendDigestWindowPair struct {
	Before ClosedResultTagBatchTrendWindow `json:"before"`
	After  ClosedResultTagBatchTrendWindow `json:"after"`
}

// ClosedResultTagBatchTrendDigestList 表示多组趋势摘要简表的稳定列表载体。
// 它用于后台一次消费多张趋势卡片，并保留总数与固定 JSON 契约。
type ClosedResultTagBatchTrendDigestList struct {
	GeneratedAt time.Time                         `json:"generatedAt"`
	Total       int                               `json:"total"`
	Items       []ClosedResultTagBatchTrendDigest `json:"items"`
}

// ClosedResultTagBatchTrendDigestListPollSnapshot 表示趋势摘要简表列表的轻量轮询快照。
// 它让轮询器、缓存层和后台卡片只读取总量、刷新结论分布与首条命中版本，而不必每次拉完整列表再二次聚合。
type ClosedResultTagBatchTrendDigestListPollSnapshot struct {
	GeneratedAt            time.Time                                          `json:"generatedAt"`
	Total                  int                                                `json:"total"`
	FirstVersion           string                                             `json:"firstVersion"`
	FirstRefreshConclusion ClosedResultTagBatchTrendRefreshConclusion         `json:"firstRefreshConclusion"`
	ByRefreshConclusion    map[ClosedResultTagBatchTrendRefreshConclusion]int `json:"byRefreshConclusion"`
}

// ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusion 表示轮询快照对比的轻量结论。
// 它让轮询层直接判断本次变化主要来自总量、首条版本、首条刷新结论、分布变化还是混合变化。
type ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusion string

const (
	// ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionUnchanged 表示轮询快照未变化。
	ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionUnchanged ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusion = "unchanged"
	// ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionTotalChanged 表示仅总量发生变化。
	ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionTotalChanged ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusion = "total_changed"
	// ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionFirstVersionChanged 表示仅首条命中版本发生变化。
	ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionFirstVersionChanged ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusion = "first_version_changed"
	// ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionFirstRefreshConclusionChanged 表示仅首条刷新结论发生变化。
	ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionFirstRefreshConclusionChanged ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusion = "first_refresh_conclusion_changed"
	// ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionRefreshDistributionChanged 表示仅刷新结论分布发生变化。
	ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionRefreshDistributionChanged ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusion = "refresh_distribution_changed"
	// ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionMixedChanged 表示轮询快照存在多类混合变化。
	ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionMixedChanged ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusion = "mixed_changed"
)

// ClosedResultTagBatchTrendDigestListPollSnapshotComparison 表示两份轮询快照之间的轻量差异摘要。
// 它只保留轮询缓存和后台卡片最关心的总量、首条命中与刷新结论分布变化，不展开完整列表 diff。
type ClosedResultTagBatchTrendDigestListPollSnapshotComparison struct {
	Changed                       bool                                                                `json:"changed"`
	Conclusion                    ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusion `json:"conclusion"`
	BeforeTotal                   int                                                                 `json:"beforeTotal"`
	AfterTotal                    int                                                                 `json:"afterTotal"`
	BeforeFirstVersion            string                                                              `json:"beforeFirstVersion"`
	AfterFirstVersion             string                                                              `json:"afterFirstVersion"`
	BeforeFirstRefreshConclusion  ClosedResultTagBatchTrendRefreshConclusion                          `json:"beforeFirstRefreshConclusion"`
	AfterFirstRefreshConclusion   ClosedResultTagBatchTrendRefreshConclusion                          `json:"afterFirstRefreshConclusion"`
	TotalChanged                  bool                                                                `json:"totalChanged"`
	FirstVersionChanged           bool                                                                `json:"firstVersionChanged"`
	FirstRefreshConclusionChanged bool                                                                `json:"firstRefreshConclusionChanged"`
	RefreshDistributionChanged    bool                                                                `json:"refreshDistributionChanged"`
	BeforeByRefreshConclusion     map[ClosedResultTagBatchTrendRefreshConclusion]int                  `json:"beforeByRefreshConclusion"`
	AfterByRefreshConclusion      map[ClosedResultTagBatchTrendRefreshConclusion]int                  `json:"afterByRefreshConclusion"`
}

// ClosedResultTagBatchTrendDigestListPollRefreshSuggestion 表示轮询快照对比后的轻量刷新建议。
// 它让缓存轮询层直接读取“无需刷新 / 建议刷新 / 必须刷新”，同时保留最小上下文避免上层自行解释。
type ClosedResultTagBatchTrendDigestListPollRefreshSuggestion struct {
	Changed                      bool                                                                `json:"changed"`
	RefreshSuggested             bool                                                                `json:"refreshSuggested"`
	Conclusion                   ClosedResultTagBatchTrendRefreshConclusion                          `json:"conclusion"`
	ComparisonConclusion         ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusion `json:"comparisonConclusion"`
	BeforeTotal                  int                                                                 `json:"beforeTotal"`
	AfterTotal                   int                                                                 `json:"afterTotal"`
	BeforeFirstVersion           string                                                              `json:"beforeFirstVersion"`
	AfterFirstVersion            string                                                              `json:"afterFirstVersion"`
	BeforeFirstRefreshConclusion ClosedResultTagBatchTrendRefreshConclusion                          `json:"beforeFirstRefreshConclusion"`
	AfterFirstRefreshConclusion  ClosedResultTagBatchTrendRefreshConclusion                          `json:"afterFirstRefreshConclusion"`
}

// ClosedResultTagBatchTrendDigestListPollReport 表示统一轮询查询报告。
// 它把当前快照、与基线的对比结果和刷新建议收敛到一个稳定载体里，方便轮询层一次消费完整结论。
type ClosedResultTagBatchTrendDigestListPollReport struct {
	Version    string                                                    `json:"version"`
	Snapshot   ClosedResultTagBatchTrendDigestListPollSnapshot           `json:"snapshot"`
	Comparison ClosedResultTagBatchTrendDigestListPollSnapshotComparison `json:"comparison"`
	Suggestion ClosedResultTagBatchTrendDigestListPollRefreshSuggestion  `json:"suggestion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusion 表示统一轮询查询报告版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusion string

const (
	// ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionUnchanged 表示报告版本未变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionUnchanged ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusion = "unchanged"
	// ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged 表示报告版本发生变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusion = "version_changed"
)

// ClosedResultTagBatchTrendDigestListPollReportVersionComparison 表示两份统一轮询查询报告的版本对比结果。
// 它只回答“版本是否变化”，让缓存轮询层不用自己拆字段或自定义比较逻辑。
type ClosedResultTagBatchTrendDigestListPollReportVersionComparison struct {
	Changed        bool                                                                     `json:"changed"`
	Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusion `json:"conclusion"`
	BeforeVersion  string                                                                   `json:"beforeVersion"`
	AfterVersion   string                                                                   `json:"afterVersion"`
	VersionChanged bool                                                                     `json:"versionChanged"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion 表示统一轮询查询报告版本对比后的轻量刷新建议。
// 它让缓存轮询层直接读取版本变化是否需要刷新，而不必自己解释版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion struct {
	Changed              bool                                                                     `json:"changed"`
	RefreshSuggested     bool                                                                     `json:"refreshSuggested"`
	Conclusion           ClosedResultTagBatchTrendRefreshConclusion                               `json:"conclusion"`
	ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusion `json:"comparisonConclusion"`
	BeforeVersion        string                                                                   `json:"beforeVersion"`
	AfterVersion         string                                                                   `json:"afterVersion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport 表示统一轮询查询报告版本对比刷新建议报告。
// 它把版本对比结果和对应刷新建议收敛到同一载体里，避免轮询层自己维护两个并行返回值。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport struct {
	Version    string                                                                `json:"version"`
	Comparison ClosedResultTagBatchTrendDigestListPollReportVersionComparison        `json:"comparison"`
	Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion `json:"suggestion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusion 表示统一刷新建议报告版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusion string

const (
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionUnchanged 表示统一刷新建议报告版本未变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionUnchanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusion = "unchanged"
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged 表示统一刷新建议报告版本发生变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusion = "version_changed"
)

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison 表示两份统一刷新建议报告的版本对比结果。
// 它只回答“统一刷新建议报告版本是否变化”，让缓存轮询层不用自己比较版本再补默认结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison struct {
	Changed        bool                                                                                         `json:"changed"`
	Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
	BeforeVersion  string                                                                                       `json:"beforeVersion"`
	AfterVersion   string                                                                                       `json:"afterVersion"`
	VersionChanged bool                                                                                         `json:"versionChanged"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion 表示统一刷新建议报告版本对比后的轻量刷新建议。
// 它让缓存轮询层直接读取统一刷新建议报告版本变化后是否需要刷新，而不必自己解释版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion struct {
	Changed              bool                                                                                         `json:"changed"`
	RefreshSuggested     bool                                                                                         `json:"refreshSuggested"`
	Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                   `json:"conclusion"`
	ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
	BeforeVersion        string                                                                                       `json:"beforeVersion"`
	AfterVersion         string                                                                                       `json:"afterVersion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport 表示统一刷新建议报告版本刷新建议报告。
// 它把统一刷新建议报告版本对比结果和对应刷新建议收敛到同一载体里，避免轮询层自己维护两个并行返回值。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport struct {
	Version    string                                                                                    `json:"version"`
	Comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison        `json:"comparison"`
	Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion `json:"suggestion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion 表示统一版本刷新建议报告的版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion string

const (
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged 表示统一版本刷新建议报告版本未变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion = "unchanged"
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged 表示统一版本刷新建议报告版本发生变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion = "version_changed"
)

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison 表示两份统一版本刷新建议报告的版本对比结果。
// 它只回答“统一版本刷新建议报告版本是否变化”，让缓存轮询层不必自己拆版本字符串再补默认结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison struct {
	Changed        bool                                                                                                             `json:"changed"`
	Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
	BeforeVersion  string                                                                                                           `json:"beforeVersion"`
	AfterVersion   string                                                                                                           `json:"afterVersion"`
	VersionChanged bool                                                                                                             `json:"versionChanged"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 表示统一版本刷新建议报告版本对比后的轻量刷新建议。
// 它让缓存轮询层直接读取统一版本刷新建议报告版本变化后是否需要刷新，而不必自己解释版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion struct {
	Changed              bool                                                                                                             `json:"changed"`
	RefreshSuggested     bool                                                                                                             `json:"refreshSuggested"`
	Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                       `json:"conclusion"`
	ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
	BeforeVersion        string                                                                                                           `json:"beforeVersion"`
	AfterVersion         string                                                                                                           `json:"afterVersion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 表示统一版本刷新建议报告版本刷新建议报告。
// 它把统一版本刷新建议报告版本对比结果和对应刷新建议收敛到同一载体里，避免轮询层自己维护两个并行返回值。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport struct {
	Version    string                                                                                                        `json:"version"`
	Comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison        `json:"comparison"`
	Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion `json:"suggestion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion 表示统一版本刷新建议报告版本刷新建议报告的版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion string

const (
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged 表示统一版本刷新建议报告版本刷新建议报告版本未变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion = "unchanged"
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged 表示统一版本刷新建议报告版本刷新建议报告版本发生变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion = "version_changed"
)

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 表示两份统一版本刷新建议报告版本刷新建议报告的版本对比结果。
// 它只回答“统一版本刷新建议报告版本刷新建议报告版本是否变化”，让缓存轮询层不必自己拆版本字符串再补默认结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison struct {
	Changed        bool                                                                                                                                 `json:"changed"`
	Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
	BeforeVersion  string                                                                                                                               `json:"beforeVersion"`
	AfterVersion   string                                                                                                                               `json:"afterVersion"`
	VersionChanged bool                                                                                                                                 `json:"versionChanged"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 表示统一版本刷新建议报告版本刷新建议报告版本对比后的轻量刷新建议。
// 它让缓存轮询层直接读取统一版本刷新建议报告版本刷新建议报告版本变化后是否需要刷新，而不必自己解释版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion struct {
	Changed              bool                                                                                                                                 `json:"changed"`
	RefreshSuggested     bool                                                                                                                                 `json:"refreshSuggested"`
	Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                           `json:"conclusion"`
	ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
	BeforeVersion        string                                                                                                                               `json:"beforeVersion"`
	AfterVersion         string                                                                                                                               `json:"afterVersion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 表示统一版本刷新建议报告版本刷新建议报告版本刷新建议报告。
// 它把统一版本刷新建议报告版本刷新建议报告版本对比结果和对应刷新建议收敛到同一载体里，避免轮询层自己维护两个并行返回值。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport struct {
	Version    string                                                                                                                            `json:"version"`
	Comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison        `json:"comparison"`
	Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion `json:"suggestion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion 表示统一版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion string

const (
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged 表示统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本未变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion = "unchanged"
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged 表示统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本发生变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion = "version_changed"
)

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 表示两份统一版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本对比结果。
// 它只回答“统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本是否变化”，让缓存轮询层不必自己拆版本字符串再补默认结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison struct {
	Changed        bool                                                                                                                                                     `json:"changed"`
	Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
	BeforeVersion  string                                                                                                                                                   `json:"beforeVersion"`
	AfterVersion   string                                                                                                                                                   `json:"afterVersion"`
	VersionChanged bool                                                                                                                                                     `json:"versionChanged"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 表示统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比后的轻量刷新建议。
// 它让缓存轮询层直接读取统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本变化后是否需要刷新，而不必自己解释版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion struct {
	Changed              bool                                                                                                                                                     `json:"changed"`
	RefreshSuggested     bool                                                                                                                                                     `json:"refreshSuggested"`
	Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                                               `json:"conclusion"`
	ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
	BeforeVersion        string                                                                                                                                                   `json:"beforeVersion"`
	AfterVersion         string                                                                                                                                                   `json:"afterVersion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 表示统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告。
// 它把统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果和对应刷新建议收敛到同一载体里，避免轮询层自己维护两个并行返回值。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport struct {
	Version    string                                                                                                                                                `json:"version"`
	Comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison        `json:"comparison"`
	Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion `json:"suggestion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion 表示统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion string

const (
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged 表示统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本未变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion = "unchanged"
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged 表示统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本发生变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion = "version_changed"
)

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 表示两份统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本对比结果。
// 它只回答“统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本是否变化”，让缓存轮询层不必自己拆版本字符串再补默认结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison struct {
	Changed        bool                                                                                                                                                                         `json:"changed"`
	Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
	BeforeVersion  string                                                                                                                                                                       `json:"beforeVersion"`
	AfterVersion   string                                                                                                                                                                       `json:"afterVersion"`
	VersionChanged bool                                                                                                                                                                         `json:"versionChanged"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 表示统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比后的轻量刷新建议。
// 它让缓存轮询层直接读取统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本变化后是否需要刷新，而不必自己解释版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion struct {
	Changed              bool                                                                                                                                                                         `json:"changed"`
	RefreshSuggested     bool                                                                                                                                                                         `json:"refreshSuggested"`
	Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                                                                   `json:"conclusion"`
	ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
	BeforeVersion        string                                                                                                                                                                       `json:"beforeVersion"`
	AfterVersion         string                                                                                                                                                                       `json:"afterVersion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 表示统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告。
// 它把统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本对比结果和对应刷新建议收敛到同一载体里，避免轮询层自己维护两个并行返回值。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport struct {
	Version    string                                                                                                                                                                    `json:"version"`
	Comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison        `json:"comparison"`
	Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion `json:"suggestion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion 表示统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion string

const (
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged 表示统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本未变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion = "unchanged"
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged 表示统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本发生变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion = "version_changed"
)

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 表示两份统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本对比结果。
// 它只回答“统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本是否变化”，让缓存轮询层不必自己拆版本字符串再补默认结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison struct {
	Changed        bool                                                                                                                                                                                             `json:"changed"`
	Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
	BeforeVersion  string                                                                                                                                                                                           `json:"beforeVersion"`
	AfterVersion   string                                                                                                                                                                                           `json:"afterVersion"`
	VersionChanged bool                                                                                                                                                                                             `json:"versionChanged"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 表示统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比后的轻量刷新建议。
// 它让缓存轮询层直接读取统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本变化后是否需要刷新，而不必自己解释版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion struct {
	Changed              bool                                                                                                                                                                                             `json:"changed"`
	RefreshSuggested     bool                                                                                                                                                                                             `json:"refreshSuggested"`
	Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                                                                                       `json:"conclusion"`
	ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
	BeforeVersion        string                                                                                                                                                                                           `json:"beforeVersion"`
	AfterVersion         string                                                                                                                                                                                           `json:"afterVersion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 表示统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告。
// 它把最深层统一版本对比结果和对应刷新建议继续收敛到同一载体里，方便轮询层直接一步消费更深层聚合语义。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport struct {
	Version    string                                                                                                                                                                                        `json:"version"`
	Comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison        `json:"comparison"`
	Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion `json:"suggestion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion 表示最深层统一版本刷新建议报告的版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion string

const (
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged 表示最深层统一版本刷新建议报告版本未变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion = "unchanged"
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged 表示最深层统一版本刷新建议报告版本发生变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion = "version_changed"
)

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 表示两份最深层统一版本刷新建议报告的版本对比结果。
// 它只回答“最深层统一版本刷新建议报告版本是否变化”，让缓存轮询层不必自己拆 version 字段再补默认结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison struct {
	Changed        bool                                                                                                                                                                                                                 `json:"changed"`
	Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
	BeforeVersion  string                                                                                                                                                                                                               `json:"beforeVersion"`
	AfterVersion   string                                                                                                                                                                                                               `json:"afterVersion"`
	VersionChanged bool                                                                                                                                                                                                                 `json:"versionChanged"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 表示最深层统一版本刷新建议报告版本对比后的轻量刷新建议。
// 它让缓存轮询层直接读取最深层统一版本刷新建议报告版本变化后是否需要刷新，而不必自己解释版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion struct {
	Changed              bool                                                                                                                                                                                                                 `json:"changed"`
	RefreshSuggested     bool                                                                                                                                                                                                                 `json:"refreshSuggested"`
	Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                                                                                                           `json:"conclusion"`
	ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
	BeforeVersion        string                                                                                                                                                                                                               `json:"beforeVersion"`
	AfterVersion         string                                                                                                                                                                                                               `json:"afterVersion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 表示最深层统一版本刷新建议报告版本刷新建议报告。
// 它把最深层统一版本对比结果和刷新建议继续收敛到同一载体里，方便轮询层直接一步消费最深层聚合语义。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport struct {
	Version    string                                                                                                                                                                                                            `json:"version"`
	Comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison        `json:"comparison"`
	Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion `json:"suggestion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion 表示最深层统一版本刷新建议报告版本刷新建议报告的版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion string

const (
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged 表示最深层统一版本刷新建议报告版本刷新建议报告版本未变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion = "unchanged"
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged 表示最深层统一版本刷新建议报告版本刷新建议报告版本发生变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion = "version_changed"
)

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 表示两份最深层统一版本刷新建议报告版本刷新建议报告的版本对比结果。
// 它只回答“最深层统一版本刷新建议报告版本刷新建议报告版本是否变化”，让缓存轮询层不必自己拆 version 字段再补默认结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison struct {
	Changed        bool                                                                                                                                                                                                                                     `json:"changed"`
	Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
	BeforeVersion  string                                                                                                                                                                                                                                   `json:"beforeVersion"`
	AfterVersion   string                                                                                                                                                                                                                                   `json:"afterVersion"`
	VersionChanged bool                                                                                                                                                                                                                                     `json:"versionChanged"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 表示最深层统一版本刷新建议报告版本刷新建议报告版本对比后的轻量刷新建议。
// 它让缓存轮询层直接读取最深层统一版本刷新建议报告版本刷新建议报告版本变化后是否需要刷新，而不必自己解释版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion struct {
	Changed              bool                                                                                                                                                                                                                                     `json:"changed"`
	RefreshSuggested     bool                                                                                                                                                                                                                                     `json:"refreshSuggested"`
	Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                                                                                                                               `json:"conclusion"`
	ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
	BeforeVersion        string                                                                                                                                                                                                                                   `json:"beforeVersion"`
	AfterVersion         string                                                                                                                                                                                                                                   `json:"afterVersion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 表示最深层统一版本刷新建议报告版本刷新建议报告版本刷新建议报告。
// 它把最深层统一版本刷新建议报告版本刷新建议报告的版本对比结果和刷新建议继续收敛到同一载体里，方便轮询层直接一步消费更深层聚合语义。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport struct {
	Version    string                                                                                                                                                                                                                                `json:"version"`
	Comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison        `json:"comparison"`
	Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion `json:"suggestion"`
}

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion 表示最深层统一版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本对比结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion string

const (
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged 表示最深层统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本未变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion = "unchanged"
	// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged 表示最深层统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本发生变化。
	ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion = "version_changed"
)

// ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 表示两份最深层统一版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本对比结果。
// 它只回答“最深层统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本是否变化”，让缓存轮询层不必自己拆 version 字段再补默认结论。
type ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison struct {
	Changed        bool                                                                                                                                                                                                                                                         `json:"changed"`
	Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
	BeforeVersion  string                                                                                                                                                                                                                                                       `json:"beforeVersion"`
	AfterVersion   string                                                                                                                                                                                                                                                       `json:"afterVersion"`
	VersionChanged bool                                                                                                                                                                                                                                                         `json:"versionChanged"`
}

// ClosedResultTagBatchTrendDigestListQuery 表示趋势摘要简表列表的轻量过滤条件。
// 当前最小实现提供刷新结论过滤、单主题过滤、多主题全集过滤、主题增量过滤和数量限制，方便后台直接驱动列表卡片读取。
type ClosedResultTagBatchTrendDigestListQuery struct {
	RefreshConclusion     ClosedResultTagBatchTrendRefreshConclusion `json:"refreshConclusion"`
	AlertTheme            ClosedResultTagBatchAlertTheme             `json:"alertTheme"`
	AlertThemesAll        []ClosedResultTagBatchAlertTheme           `json:"alertThemesAll"`
	AddedAlertTheme       ClosedResultTagBatchAlertTheme             `json:"addedAlertTheme"`
	AddedAlertThemesAll   []ClosedResultTagBatchAlertTheme           `json:"addedAlertThemesAll"`
	RemovedAlertTheme     ClosedResultTagBatchAlertTheme             `json:"removedAlertTheme"`
	RemovedAlertThemesAll []ClosedResultTagBatchAlertTheme           `json:"removedAlertThemesAll"`
	Limit                 int                                        `json:"limit"`
}

// MarshalJSON 固定关闭结果批量治理趋势对比摘要的 JSON 契约。
// 这里保证空标签数组也稳定输出，方便轮询器和缓存层长期依赖。
func (comparison ClosedResultTagBatchTrendComparison) MarshalJSON() ([]byte, error) {
	type jsonComparison struct {
		GeneratedAt              time.Time                                  `json:"generatedAt"`
		BeforeVersion            string                                     `json:"beforeVersion"`
		AfterVersion             string                                     `json:"afterVersion"`
		BeforeConclusion         ClosedResultTagBatchTrendConclusion        `json:"beforeConclusion"`
		AfterConclusion          ClosedResultTagBatchTrendConclusion        `json:"afterConclusion"`
		Changed                  bool                                       `json:"changed"`
		RefreshSuggested         bool                                       `json:"refreshSuggested"`
		Conclusion               ClosedResultTagBatchTrendRefreshConclusion `json:"conclusion"`
		LatestTotalUpdatedDelta  int                                        `json:"latestTotalUpdatedDelta"`
		LatestDominantCountDelta int                                        `json:"latestDominantCountDelta"`
		AddedAlertThemes         []ClosedResultTagBatchAlertTheme           `json:"addedAlertThemes"`
		RemovedAlertThemes       []ClosedResultTagBatchAlertTheme           `json:"removedAlertThemes"`
	}
	return json.Marshal(jsonComparison{
		GeneratedAt:              comparison.GeneratedAt,
		BeforeVersion:            comparison.BeforeVersion,
		AfterVersion:             comparison.AfterVersion,
		BeforeConclusion:         comparison.BeforeConclusion,
		AfterConclusion:          comparison.AfterConclusion,
		Changed:                  comparison.Changed,
		RefreshSuggested:         comparison.RefreshSuggested,
		Conclusion:               comparison.Conclusion,
		LatestTotalUpdatedDelta:  comparison.LatestTotalUpdatedDelta,
		LatestDominantCountDelta: comparison.LatestDominantCountDelta,
		AddedAlertThemes:         cloneClosedResultTagBatchAlertThemes(comparison.AddedAlertThemes),
		RemovedAlertThemes:       cloneClosedResultTagBatchAlertThemes(comparison.RemovedAlertThemes),
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表的 JSON 契约。
// 这里保证主题数组在空路径下也稳定输出，方便后台卡片和缓存层长期依赖。
func (digest ClosedResultTagBatchTrendDigest) MarshalJSON() ([]byte, error) {
	type jsonDigest struct {
		GeneratedAt         time.Time                                  `json:"generatedAt"`
		Version             string                                     `json:"version"`
		TrendConclusion     ClosedResultTagBatchTrendConclusion        `json:"trendConclusion"`
		RefreshConclusion   ClosedResultTagBatchTrendRefreshConclusion `json:"refreshConclusion"`
		LatestTotalUpdated  int                                        `json:"latestTotalUpdated"`
		LatestDominantCount int                                        `json:"latestDominantCount"`
		AlertThemes         []ClosedResultTagBatchAlertTheme           `json:"alertThemes"`
		AddedAlertThemes    []ClosedResultTagBatchAlertTheme           `json:"addedAlertThemes"`
		RemovedAlertThemes  []ClosedResultTagBatchAlertTheme           `json:"removedAlertThemes"`
	}
	return json.Marshal(jsonDigest{
		GeneratedAt:         digest.GeneratedAt,
		Version:             digest.Version,
		TrendConclusion:     digest.TrendConclusion,
		RefreshConclusion:   digest.RefreshConclusion,
		LatestTotalUpdated:  digest.LatestTotalUpdated,
		LatestDominantCount: digest.LatestDominantCount,
		AlertThemes:         cloneClosedResultTagBatchAlertThemes(digest.AlertThemes),
		AddedAlertThemes:    cloneClosedResultTagBatchAlertThemes(digest.AddedAlertThemes),
		RemovedAlertThemes:  cloneClosedResultTagBatchAlertThemes(digest.RemovedAlertThemes),
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表的 JSON 契约。
// 这里保证空 items 数组也稳定输出，方便后台长期缓存和直接渲染。
func (list ClosedResultTagBatchTrendDigestList) MarshalJSON() ([]byte, error) {
	type jsonList struct {
		GeneratedAt time.Time                         `json:"generatedAt"`
		Total       int                               `json:"total"`
		Items       []ClosedResultTagBatchTrendDigest `json:"items"`
	}
	items := make([]ClosedResultTagBatchTrendDigest, len(list.Items))
	copy(items, list.Items)
	return json.Marshal(jsonList{
		GeneratedAt: list.GeneratedAt,
		Total:       list.Total,
		Items:       items,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表轮询快照的 JSON 契约。
// 这里保证空刷新结论分布也稳定输出为空对象，方便轮询缓存和后台卡片长期依赖。
func (snapshot ClosedResultTagBatchTrendDigestListPollSnapshot) MarshalJSON() ([]byte, error) {
	type jsonSnapshot struct {
		GeneratedAt            time.Time                                          `json:"generatedAt"`
		Total                  int                                                `json:"total"`
		FirstVersion           string                                             `json:"firstVersion"`
		FirstRefreshConclusion ClosedResultTagBatchTrendRefreshConclusion         `json:"firstRefreshConclusion"`
		ByRefreshConclusion    map[ClosedResultTagBatchTrendRefreshConclusion]int `json:"byRefreshConclusion"`
	}
	return json.Marshal(jsonSnapshot{
		GeneratedAt:            snapshot.GeneratedAt,
		Total:                  snapshot.Total,
		FirstVersion:           snapshot.FirstVersion,
		FirstRefreshConclusion: snapshot.FirstRefreshConclusion,
		ByRefreshConclusion:    cloneClosedResultTagBatchTrendRefreshConclusionCounts(snapshot.ByRefreshConclusion),
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表轮询快照对比的 JSON 契约。
// 这里保证前后刷新结论分布都稳定输出为空对象，方便轮询缓存层直接比较和长期依赖。
func (comparison ClosedResultTagBatchTrendDigestListPollSnapshotComparison) MarshalJSON() ([]byte, error) {
	type jsonComparison struct {
		Changed                       bool                                                                `json:"changed"`
		Conclusion                    ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusion `json:"conclusion"`
		BeforeTotal                   int                                                                 `json:"beforeTotal"`
		AfterTotal                    int                                                                 `json:"afterTotal"`
		BeforeFirstVersion            string                                                              `json:"beforeFirstVersion"`
		AfterFirstVersion             string                                                              `json:"afterFirstVersion"`
		BeforeFirstRefreshConclusion  ClosedResultTagBatchTrendRefreshConclusion                          `json:"beforeFirstRefreshConclusion"`
		AfterFirstRefreshConclusion   ClosedResultTagBatchTrendRefreshConclusion                          `json:"afterFirstRefreshConclusion"`
		TotalChanged                  bool                                                                `json:"totalChanged"`
		FirstVersionChanged           bool                                                                `json:"firstVersionChanged"`
		FirstRefreshConclusionChanged bool                                                                `json:"firstRefreshConclusionChanged"`
		RefreshDistributionChanged    bool                                                                `json:"refreshDistributionChanged"`
		BeforeByRefreshConclusion     map[ClosedResultTagBatchTrendRefreshConclusion]int                  `json:"beforeByRefreshConclusion"`
		AfterByRefreshConclusion      map[ClosedResultTagBatchTrendRefreshConclusion]int                  `json:"afterByRefreshConclusion"`
	}
	return json.Marshal(jsonComparison{
		Changed:                       comparison.Changed,
		Conclusion:                    comparison.Conclusion,
		BeforeTotal:                   comparison.BeforeTotal,
		AfterTotal:                    comparison.AfterTotal,
		BeforeFirstVersion:            comparison.BeforeFirstVersion,
		AfterFirstVersion:             comparison.AfterFirstVersion,
		BeforeFirstRefreshConclusion:  comparison.BeforeFirstRefreshConclusion,
		AfterFirstRefreshConclusion:   comparison.AfterFirstRefreshConclusion,
		TotalChanged:                  comparison.TotalChanged,
		FirstVersionChanged:           comparison.FirstVersionChanged,
		FirstRefreshConclusionChanged: comparison.FirstRefreshConclusionChanged,
		RefreshDistributionChanged:    comparison.RefreshDistributionChanged,
		BeforeByRefreshConclusion:     cloneClosedResultTagBatchTrendRefreshConclusionCounts(comparison.BeforeByRefreshConclusion),
		AfterByRefreshConclusion:      cloneClosedResultTagBatchTrendRefreshConclusionCounts(comparison.AfterByRefreshConclusion),
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表轮询快照刷新建议的 JSON 契约。
// 这里保证空路径下也稳定导出默认刷新结论，方便轮询缓存和后台卡片长期依赖。
func (suggestion ClosedResultTagBatchTrendDigestListPollRefreshSuggestion) MarshalJSON() ([]byte, error) {
	type jsonSuggestion struct {
		Changed                      bool                                                                `json:"changed"`
		RefreshSuggested             bool                                                                `json:"refreshSuggested"`
		Conclusion                   ClosedResultTagBatchTrendRefreshConclusion                          `json:"conclusion"`
		ComparisonConclusion         ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusion `json:"comparisonConclusion"`
		BeforeTotal                  int                                                                 `json:"beforeTotal"`
		AfterTotal                   int                                                                 `json:"afterTotal"`
		BeforeFirstVersion           string                                                              `json:"beforeFirstVersion"`
		AfterFirstVersion            string                                                              `json:"afterFirstVersion"`
		BeforeFirstRefreshConclusion ClosedResultTagBatchTrendRefreshConclusion                          `json:"beforeFirstRefreshConclusion"`
		AfterFirstRefreshConclusion  ClosedResultTagBatchTrendRefreshConclusion                          `json:"afterFirstRefreshConclusion"`
	}
	conclusion := suggestion.Conclusion
	if conclusion == "" {
		conclusion = ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded
	}
	return json.Marshal(jsonSuggestion{
		Changed:                      suggestion.Changed,
		RefreshSuggested:             suggestion.RefreshSuggested,
		Conclusion:                   conclusion,
		ComparisonConclusion:         suggestion.ComparisonConclusion,
		BeforeTotal:                  suggestion.BeforeTotal,
		AfterTotal:                   suggestion.AfterTotal,
		BeforeFirstVersion:           suggestion.BeforeFirstVersion,
		AfterFirstVersion:            suggestion.AfterFirstVersion,
		BeforeFirstRefreshConclusion: suggestion.BeforeFirstRefreshConclusion,
		AfterFirstRefreshConclusion:  suggestion.AfterFirstRefreshConclusion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表轮询查询报告的 JSON 契约。
// 这里保证空路径下嵌套快照、对比和建议也稳定输出，方便轮询缓存与后台直接长期依赖。
func (report ClosedResultTagBatchTrendDigestListPollReport) MarshalJSON() ([]byte, error) {
	type jsonReport struct {
		Version    string                                                    `json:"version"`
		Snapshot   ClosedResultTagBatchTrendDigestListPollSnapshot           `json:"snapshot"`
		Comparison ClosedResultTagBatchTrendDigestListPollSnapshotComparison `json:"comparison"`
		Suggestion ClosedResultTagBatchTrendDigestListPollRefreshSuggestion  `json:"suggestion"`
	}
	return json.Marshal(jsonReport{
		Version:    report.Version,
		Snapshot:   report.Snapshot,
		Comparison: report.Comparison,
		Suggestion: report.Suggestion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表轮询查询报告版本对比的 JSON 契约。
// 这里保证空路径下也稳定导出对比字段，方便缓存轮询和后台直接长期依赖。
func (comparison ClosedResultTagBatchTrendDigestListPollReportVersionComparison) MarshalJSON() ([]byte, error) {
	type jsonComparison struct {
		Changed        bool                                                                     `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                   `json:"beforeVersion"`
		AfterVersion   string                                                                   `json:"afterVersion"`
		VersionChanged bool                                                                     `json:"versionChanged"`
	}
	return json.Marshal(jsonComparison{
		Changed:        comparison.Changed,
		Conclusion:     comparison.Conclusion,
		BeforeVersion:  comparison.BeforeVersion,
		AfterVersion:   comparison.AfterVersion,
		VersionChanged: comparison.VersionChanged,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表轮询查询报告版本刷新建议的 JSON 契约。
// 这里保证空路径下也稳定导出默认刷新结论，方便缓存轮询和后台长期依赖。
func (suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion) MarshalJSON() ([]byte, error) {
	type jsonSuggestion struct {
		Changed              bool                                                                     `json:"changed"`
		RefreshSuggested     bool                                                                     `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                               `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                   `json:"beforeVersion"`
		AfterVersion         string                                                                   `json:"afterVersion"`
	}
	conclusion := suggestion.Conclusion
	if conclusion == "" {
		conclusion = ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded
	}
	return json.Marshal(jsonSuggestion{
		Changed:              suggestion.Changed,
		RefreshSuggested:     suggestion.RefreshSuggested,
		Conclusion:           conclusion,
		ComparisonConclusion: suggestion.ComparisonConclusion,
		BeforeVersion:        suggestion.BeforeVersion,
		AfterVersion:         suggestion.AfterVersion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表轮询查询报告版本刷新建议报告的 JSON 契约。
// 这里保证空路径下嵌套对比和建议也稳定输出，方便缓存轮询和后台长期依赖。
func (report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport) MarshalJSON() ([]byte, error) {
	type jsonReport struct {
		Version    string                                                                `json:"version"`
		Comparison ClosedResultTagBatchTrendDigestListPollReportVersionComparison        `json:"comparison"`
		Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion `json:"suggestion"`
	}
	return json.Marshal(jsonReport{
		Version:    report.Version,
		Comparison: report.Comparison,
		Suggestion: report.Suggestion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一刷新建议报告版本对比的 JSON 契约。
// 这里保证空路径下也稳定导出对比字段，方便缓存轮询和后台长期依赖。
func (comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison) MarshalJSON() ([]byte, error) {
	type jsonComparison struct {
		Changed        bool                                                                                         `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                       `json:"beforeVersion"`
		AfterVersion   string                                                                                       `json:"afterVersion"`
		VersionChanged bool                                                                                         `json:"versionChanged"`
	}
	return json.Marshal(jsonComparison{
		Changed:        comparison.Changed,
		Conclusion:     comparison.Conclusion,
		BeforeVersion:  comparison.BeforeVersion,
		AfterVersion:   comparison.AfterVersion,
		VersionChanged: comparison.VersionChanged,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一刷新建议报告版本刷新建议的 JSON 契约。
// 这里保证空路径下也稳定导出默认刷新结论，方便缓存轮询和后台长期依赖。
func (suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion) MarshalJSON() ([]byte, error) {
	type jsonSuggestion struct {
		Changed              bool                                                                                         `json:"changed"`
		RefreshSuggested     bool                                                                                         `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                   `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                                       `json:"beforeVersion"`
		AfterVersion         string                                                                                       `json:"afterVersion"`
	}
	conclusion := suggestion.Conclusion
	if conclusion == "" {
		conclusion = ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded
	}
	return json.Marshal(jsonSuggestion{
		Changed:              suggestion.Changed,
		RefreshSuggested:     suggestion.RefreshSuggested,
		Conclusion:           conclusion,
		ComparisonConclusion: suggestion.ComparisonConclusion,
		BeforeVersion:        suggestion.BeforeVersion,
		AfterVersion:         suggestion.AfterVersion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一刷新建议报告版本刷新建议报告的 JSON 契约。
// 这里保证空路径下嵌套对比和建议也稳定输出，方便缓存轮询和后台长期依赖。
func (report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport) MarshalJSON() ([]byte, error) {
	type jsonReport struct {
		Version    string                                                                                    `json:"version"`
		Comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison        `json:"comparison"`
		Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion `json:"suggestion"`
	}
	return json.Marshal(jsonReport{
		Version:    report.Version,
		Comparison: report.Comparison,
		Suggestion: report.Suggestion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本对比的 JSON 契约。
// 这里保证空路径下也稳定导出对比字段，方便缓存轮询和后台长期依赖。
func (comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison) MarshalJSON() ([]byte, error) {
	type jsonComparison struct {
		Changed        bool                                                                                                             `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                                           `json:"beforeVersion"`
		AfterVersion   string                                                                                                           `json:"afterVersion"`
		VersionChanged bool                                                                                                             `json:"versionChanged"`
	}
	return json.Marshal(jsonComparison{
		Changed:        comparison.Changed,
		Conclusion:     comparison.Conclusion,
		BeforeVersion:  comparison.BeforeVersion,
		AfterVersion:   comparison.AfterVersion,
		VersionChanged: comparison.VersionChanged,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议的 JSON 契约。
// 这里保证空路径下也稳定导出默认刷新结论，方便缓存轮询和后台长期依赖。
func (suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion) MarshalJSON() ([]byte, error) {
	type jsonSuggestion struct {
		Changed              bool                                                                                                             `json:"changed"`
		RefreshSuggested     bool                                                                                                             `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                       `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                                                           `json:"beforeVersion"`
		AfterVersion         string                                                                                                           `json:"afterVersion"`
	}
	conclusion := suggestion.Conclusion
	if conclusion == "" {
		conclusion = ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded
	}
	return json.Marshal(jsonSuggestion{
		Changed:              suggestion.Changed,
		RefreshSuggested:     suggestion.RefreshSuggested,
		Conclusion:           conclusion,
		ComparisonConclusion: suggestion.ComparisonConclusion,
		BeforeVersion:        suggestion.BeforeVersion,
		AfterVersion:         suggestion.AfterVersion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告的 JSON 契约。
// 这里保证空路径下嵌套对比和建议也稳定输出，方便缓存轮询和后台长期依赖。
func (report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) MarshalJSON() ([]byte, error) {
	type jsonReport struct {
		Version    string                                                                                                        `json:"version"`
		Comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison        `json:"comparison"`
		Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion `json:"suggestion"`
	}
	return json.Marshal(jsonReport{
		Version:    report.Version,
		Comparison: report.Comparison,
		Suggestion: report.Suggestion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本对比的 JSON 契约。
// 这里保证空路径下也稳定导出对比字段，方便缓存轮询和后台长期依赖。
func (comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) MarshalJSON() ([]byte, error) {
	type jsonComparison struct {
		Changed        bool                                                                                                                                 `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                                                               `json:"beforeVersion"`
		AfterVersion   string                                                                                                                               `json:"afterVersion"`
		VersionChanged bool                                                                                                                                 `json:"versionChanged"`
	}
	return json.Marshal(jsonComparison{
		Changed:        comparison.Changed,
		Conclusion:     comparison.Conclusion,
		BeforeVersion:  comparison.BeforeVersion,
		AfterVersion:   comparison.AfterVersion,
		VersionChanged: comparison.VersionChanged,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议的 JSON 契约。
// 这里保证空路径下也稳定导出默认刷新结论，方便缓存轮询和后台长期依赖。
func (suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion) MarshalJSON() ([]byte, error) {
	type jsonSuggestion struct {
		Changed              bool                                                                                                                                 `json:"changed"`
		RefreshSuggested     bool                                                                                                                                 `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                           `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                                                                               `json:"beforeVersion"`
		AfterVersion         string                                                                                                                               `json:"afterVersion"`
	}
	conclusion := suggestion.Conclusion
	if conclusion == "" {
		conclusion = ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded
	}
	return json.Marshal(jsonSuggestion{
		Changed:              suggestion.Changed,
		RefreshSuggested:     suggestion.RefreshSuggested,
		Conclusion:           conclusion,
		ComparisonConclusion: suggestion.ComparisonConclusion,
		BeforeVersion:        suggestion.BeforeVersion,
		AfterVersion:         suggestion.AfterVersion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告的 JSON 契约。
// 这里保证空路径下嵌套对比和建议也稳定输出，方便缓存轮询和后台长期依赖。
func (report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) MarshalJSON() ([]byte, error) {
	type jsonReport struct {
		Version    string                                                                                                                            `json:"version"`
		Comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison        `json:"comparison"`
		Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion `json:"suggestion"`
	}
	return json.Marshal(jsonReport{
		Version:    report.Version,
		Comparison: report.Comparison,
		Suggestion: report.Suggestion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比的 JSON 契约。
// 这里保证空路径下也稳定导出对比字段，方便缓存轮询和后台长期依赖。
func (comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) MarshalJSON() ([]byte, error) {
	type jsonComparison struct {
		Changed        bool                                                                                                                                                     `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                                                                                   `json:"beforeVersion"`
		AfterVersion   string                                                                                                                                                   `json:"afterVersion"`
		VersionChanged bool                                                                                                                                                     `json:"versionChanged"`
	}
	return json.Marshal(jsonComparison{
		Changed:        comparison.Changed,
		Conclusion:     comparison.Conclusion,
		BeforeVersion:  comparison.BeforeVersion,
		AfterVersion:   comparison.AfterVersion,
		VersionChanged: comparison.VersionChanged,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议的 JSON 契约。
// 这里保证空路径下也稳定导出默认刷新结论，方便缓存轮询和后台长期依赖。
func (suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion) MarshalJSON() ([]byte, error) {
	type jsonSuggestion struct {
		Changed              bool                                                                                                                                                     `json:"changed"`
		RefreshSuggested     bool                                                                                                                                                     `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                                               `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                                                                                                   `json:"beforeVersion"`
		AfterVersion         string                                                                                                                                                   `json:"afterVersion"`
	}
	conclusion := suggestion.Conclusion
	if conclusion == "" {
		conclusion = ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded
	}
	return json.Marshal(jsonSuggestion{
		Changed:              suggestion.Changed,
		RefreshSuggested:     suggestion.RefreshSuggested,
		Conclusion:           conclusion,
		ComparisonConclusion: suggestion.ComparisonConclusion,
		BeforeVersion:        suggestion.BeforeVersion,
		AfterVersion:         suggestion.AfterVersion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告的 JSON 契约。
// 这里保证空路径下嵌套对比和建议也稳定输出，方便缓存轮询和后台长期依赖。
func (report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) MarshalJSON() ([]byte, error) {
	type jsonReport struct {
		Version    string                                                                                                                                                `json:"version"`
		Comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison        `json:"comparison"`
		Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion `json:"suggestion"`
	}
	return json.Marshal(jsonReport{
		Version:    report.Version,
		Comparison: report.Comparison,
		Suggestion: report.Suggestion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比的 JSON 契约。
// 这里保证空路径下也稳定导出对比字段，方便缓存轮询和后台长期依赖。
func (comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) MarshalJSON() ([]byte, error) {
	type jsonComparison struct {
		Changed        bool                                                                                                                                                                         `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                                                                                                       `json:"beforeVersion"`
		AfterVersion   string                                                                                                                                                                       `json:"afterVersion"`
		VersionChanged bool                                                                                                                                                                         `json:"versionChanged"`
	}
	return json.Marshal(jsonComparison{
		Changed:        comparison.Changed,
		Conclusion:     comparison.Conclusion,
		BeforeVersion:  comparison.BeforeVersion,
		AfterVersion:   comparison.AfterVersion,
		VersionChanged: comparison.VersionChanged,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议的 JSON 契约。
// 这里保证空路径下也稳定导出默认刷新结论，方便缓存轮询和后台长期依赖。
func (suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion) MarshalJSON() ([]byte, error) {
	type jsonSuggestion struct {
		Changed              bool                                                                                                                                                                         `json:"changed"`
		RefreshSuggested     bool                                                                                                                                                                         `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                                                                   `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                                                                                                                       `json:"beforeVersion"`
		AfterVersion         string                                                                                                                                                                       `json:"afterVersion"`
	}
	conclusion := suggestion.Conclusion
	if conclusion == "" {
		conclusion = ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded
	}
	return json.Marshal(jsonSuggestion{
		Changed:              suggestion.Changed,
		RefreshSuggested:     suggestion.RefreshSuggested,
		Conclusion:           conclusion,
		ComparisonConclusion: suggestion.ComparisonConclusion,
		BeforeVersion:        suggestion.BeforeVersion,
		AfterVersion:         suggestion.AfterVersion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告的 JSON 契约。
// 这里保证空路径下嵌套对比和建议也稳定输出，方便缓存轮询和后台长期依赖。
func (report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) MarshalJSON() ([]byte, error) {
	type jsonReport struct {
		Version    string                                                                                                                                                                    `json:"version"`
		Comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison        `json:"comparison"`
		Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion `json:"suggestion"`
	}
	return json.Marshal(jsonReport{
		Version:    report.Version,
		Comparison: report.Comparison,
		Suggestion: report.Suggestion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比的 JSON 契约。
// 这里保证空路径下也稳定导出对比字段，方便缓存轮询和后台长期依赖。
func (comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) MarshalJSON() ([]byte, error) {
	type jsonComparison struct {
		Changed        bool                                                                                                                                                                                             `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                                                                                                                           `json:"beforeVersion"`
		AfterVersion   string                                                                                                                                                                                           `json:"afterVersion"`
		VersionChanged bool                                                                                                                                                                                             `json:"versionChanged"`
	}
	return json.Marshal(jsonComparison{
		Changed:        comparison.Changed,
		Conclusion:     comparison.Conclusion,
		BeforeVersion:  comparison.BeforeVersion,
		AfterVersion:   comparison.AfterVersion,
		VersionChanged: comparison.VersionChanged,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告的 JSON 契约。
// 这里保证空路径下嵌套对比和建议也稳定输出，方便缓存轮询和后台长期依赖。
func (report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) MarshalJSON() ([]byte, error) {
	type jsonReport struct {
		Version    string                                                                                                                                                                                        `json:"version"`
		Comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison        `json:"comparison"`
		Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion `json:"suggestion"`
	}
	return json.Marshal(jsonReport{
		Version:    report.Version,
		Comparison: report.Comparison,
		Suggestion: report.Suggestion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告版本对比的 JSON 契约。
// 这里保证空路径下也稳定导出对比字段，方便缓存轮询和后台长期依赖。
func (comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) MarshalJSON() ([]byte, error) {
	type jsonComparison struct {
		Changed        bool                                                                                                                                                                                                                 `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                                                                                                                                               `json:"beforeVersion"`
		AfterVersion   string                                                                                                                                                                                                               `json:"afterVersion"`
		VersionChanged bool                                                                                                                                                                                                                 `json:"versionChanged"`
	}
	return json.Marshal(jsonComparison{
		Changed:        comparison.Changed,
		Conclusion:     comparison.Conclusion,
		BeforeVersion:  comparison.BeforeVersion,
		AfterVersion:   comparison.AfterVersion,
		VersionChanged: comparison.VersionChanged,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议的 JSON 契约。
// 这里保证空路径下也稳定导出默认刷新结论，方便缓存轮询和后台长期依赖。
func (suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion) MarshalJSON() ([]byte, error) {
	type jsonSuggestion struct {
		Changed              bool                                                                                                                                                                                                                 `json:"changed"`
		RefreshSuggested     bool                                                                                                                                                                                                                 `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                                                                                                           `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                                                                                                                                                               `json:"beforeVersion"`
		AfterVersion         string                                                                                                                                                                                                               `json:"afterVersion"`
	}
	conclusion := suggestion.Conclusion
	if conclusion == "" {
		conclusion = ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded
	}
	return json.Marshal(jsonSuggestion{
		Changed:              suggestion.Changed,
		RefreshSuggested:     suggestion.RefreshSuggested,
		Conclusion:           conclusion,
		ComparisonConclusion: suggestion.ComparisonConclusion,
		BeforeVersion:        suggestion.BeforeVersion,
		AfterVersion:         suggestion.AfterVersion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告版本刷新建议报告的 JSON 契约。
// 这里保证空路径下嵌套对比和建议也稳定输出，方便缓存轮询和后台长期依赖。
func (report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) MarshalJSON() ([]byte, error) {
	type jsonReport struct {
		Version    string                                                                                                                                                                                                            `json:"version"`
		Comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison        `json:"comparison"`
		Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion `json:"suggestion"`
	}
	return json.Marshal(jsonReport{
		Version:    report.Version,
		Comparison: report.Comparison,
		Suggestion: report.Suggestion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告版本刷新建议报告版本对比的 JSON 契约。
// 这里保证空路径下也稳定导出对比字段，方便缓存轮询和后台长期依赖。
func (comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) MarshalJSON() ([]byte, error) {
	type jsonComparison struct {
		Changed        bool                                                                                                                                                                                                                                     `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                                                                                                                                                                   `json:"beforeVersion"`
		AfterVersion   string                                                                                                                                                                                                                                   `json:"afterVersion"`
		VersionChanged bool                                                                                                                                                                                                                                     `json:"versionChanged"`
	}
	return json.Marshal(jsonComparison{
		Changed:        comparison.Changed,
		Conclusion:     comparison.Conclusion,
		BeforeVersion:  comparison.BeforeVersion,
		AfterVersion:   comparison.AfterVersion,
		VersionChanged: comparison.VersionChanged,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告版本刷新建议报告版本刷新建议的 JSON 契约。
// 这里保证空路径下也稳定导出默认刷新结论，方便缓存轮询和后台长期依赖。
func (suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion) MarshalJSON() ([]byte, error) {
	type jsonSuggestion struct {
		Changed              bool                                                                                                                                                                                                                                     `json:"changed"`
		RefreshSuggested     bool                                                                                                                                                                                                                                     `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                                                                                                                               `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                                                                                                                                                                                   `json:"beforeVersion"`
		AfterVersion         string                                                                                                                                                                                                                                   `json:"afterVersion"`
	}
	conclusion := suggestion.Conclusion
	if conclusion == "" {
		conclusion = ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded
	}
	return json.Marshal(jsonSuggestion{
		Changed:              suggestion.Changed,
		RefreshSuggested:     suggestion.RefreshSuggested,
		Conclusion:           conclusion,
		ComparisonConclusion: suggestion.ComparisonConclusion,
		BeforeVersion:        suggestion.BeforeVersion,
		AfterVersion:         suggestion.AfterVersion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告版本刷新建议报告版本刷新建议报告的 JSON 契约。
// 这里保证空路径下嵌套对比和建议也稳定输出，方便缓存轮询和后台长期依赖。
func (report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) MarshalJSON() ([]byte, error) {
	type jsonReport struct {
		Version    string                                                                                                                                                                                                                                `json:"version"`
		Comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison        `json:"comparison"`
		Suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion `json:"suggestion"`
	}
	return json.Marshal(jsonReport{
		Version:    report.Version,
		Comparison: report.Comparison,
		Suggestion: report.Suggestion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表最深层统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比的 JSON 契约。
// 这里保证空路径下也稳定导出对比字段，方便缓存轮询和后台长期依赖。
func (comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) MarshalJSON() ([]byte, error) {
	type jsonComparison struct {
		Changed        bool                                                                                                                                                                                                                                                         `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                                                                                                                                                                                       `json:"beforeVersion"`
		AfterVersion   string                                                                                                                                                                                                                                                       `json:"afterVersion"`
		VersionChanged bool                                                                                                                                                                                                                                                         `json:"versionChanged"`
	}
	return json.Marshal(jsonComparison{
		Changed:        comparison.Changed,
		Conclusion:     comparison.Conclusion,
		BeforeVersion:  comparison.BeforeVersion,
		AfterVersion:   comparison.AfterVersion,
		VersionChanged: comparison.VersionChanged,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势摘要简表列表统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议的 JSON 契约。
// 这里保证空路径下也稳定导出默认刷新结论，方便缓存轮询和后台长期依赖。
func (suggestion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion) MarshalJSON() ([]byte, error) {
	type jsonSuggestion struct {
		Changed              bool                                                                                                                                                                                             `json:"changed"`
		RefreshSuggested     bool                                                                                                                                                                                             `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                                                                                       `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                                                                                                                                           `json:"beforeVersion"`
		AfterVersion         string                                                                                                                                                                                           `json:"afterVersion"`
	}
	conclusion := suggestion.Conclusion
	if conclusion == "" {
		conclusion = ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded
	}
	return json.Marshal(jsonSuggestion{
		Changed:              suggestion.Changed,
		RefreshSuggested:     suggestion.RefreshSuggested,
		Conclusion:           conclusion,
		ComparisonConclusion: suggestion.ComparisonConclusion,
		BeforeVersion:        suggestion.BeforeVersion,
		AfterVersion:         suggestion.AfterVersion,
	})
}

// MarshalJSON 固定关闭结果批量治理趋势窗口的 JSON 契约。
// 这里保证空 points 数组也稳定输出，方便外部轮询和缓存。
func (window ClosedResultTagBatchTrendWindow) MarshalJSON() ([]byte, error) {
	type jsonWindow struct {
		GeneratedAt           time.Time                           `json:"generatedAt"`
		Version               string                              `json:"version"`
		TotalProfiles         int                                 `json:"totalProfiles"`
		BaselineTotalUpdated  int                                 `json:"baselineTotalUpdated"`
		LatestTotalUpdated    int                                 `json:"latestTotalUpdated"`
		BaselineDominantCount int                                 `json:"baselineDominantCount"`
		LatestDominantCount   int                                 `json:"latestDominantCount"`
		Conclusion            ClosedResultTagBatchTrendConclusion `json:"conclusion"`
		AlertThemes           []ClosedResultTagBatchAlertTheme    `json:"alertThemes"`
		Points                []ClosedResultTagBatchTrendPoint    `json:"points"`
	}
	return json.Marshal(jsonWindow{
		GeneratedAt:           window.GeneratedAt,
		Version:               window.Version,
		TotalProfiles:         window.TotalProfiles,
		BaselineTotalUpdated:  window.BaselineTotalUpdated,
		LatestTotalUpdated:    window.LatestTotalUpdated,
		BaselineDominantCount: window.BaselineDominantCount,
		LatestDominantCount:   window.LatestDominantCount,
		Conclusion:            window.Conclusion,
		AlertThemes:           cloneClosedResultTagBatchAlertThemes(window.AlertThemes),
		Points:                cloneClosedResultTagBatchTrendPoints(window.Points),
	})
}

// MarshalJSON 固定关闭结果批量治理画像摘要的 JSON 契约。
// 这里保证空动作数组也稳定输出，方便后台缓存和画像面板长期依赖。
func (summary ClosedResultTagBatchProfileSummary) MarshalJSON() ([]byte, error) {
	type jsonSummary struct {
		GeneratedAt         time.Time                         `json:"generatedAt"`
		TotalMutations      int                               `json:"totalMutations"`
		TotalUpdated        int                               `json:"totalUpdated"`
		TradeUpdated        int                               `json:"tradeUpdated"`
		AuctionUpdated      int                               `json:"auctionUpdated"`
		DominantActionMode  ClosedResultTagBatchActionMode    `json:"dominantActionMode"`
		DominantActionTag   string                            `json:"dominantActionTag"`
		DominantActionCount int                               `json:"dominantActionCount"`
		TopActions          []ClosedResultTagBatchActionCount `json:"topActions"`
		AlertThemes         []ClosedResultTagBatchAlertTheme  `json:"alertThemes"`
	}
	return json.Marshal(jsonSummary{
		GeneratedAt:         summary.GeneratedAt,
		TotalMutations:      summary.TotalMutations,
		TotalUpdated:        summary.TotalUpdated,
		TradeUpdated:        summary.TradeUpdated,
		AuctionUpdated:      summary.AuctionUpdated,
		DominantActionMode:  summary.DominantActionMode,
		DominantActionTag:   summary.DominantActionTag,
		DominantActionCount: summary.DominantActionCount,
		TopActions:          cloneClosedResultTagBatchActionCounts(summary.TopActions),
		AlertThemes:         cloneClosedResultTagBatchAlertThemes(summary.AlertThemes),
	})
}

// MarshalJSON 固定关闭结果标签批量治理结果的 JSON 契约。
// 这里保证空数组也会稳定输出，便于后台任务结果长期缓存和审计。
func (summary ClosedResultTagBatchMutationSummary) MarshalJSON() ([]byte, error) {
	type jsonSummary struct {
		GeneratedAt       time.Time `json:"generatedAt"`
		AddedTags         []string  `json:"addedTags"`
		RemovedTags       []string  `json:"removedTags"`
		TradeUpdated      int       `json:"tradeUpdated"`
		AuctionUpdated    int       `json:"auctionUpdated"`
		TotalUpdated      int       `json:"totalUpdated"`
		TradeSessionIDs   []string  `json:"tradeSessionIds"`
		AuctionListingIDs []string  `json:"auctionListingIds"`
	}
	return json.Marshal(jsonSummary{
		GeneratedAt:       summary.GeneratedAt,
		AddedTags:         cloneClosedResultAuditTagList(summary.AddedTags),
		RemovedTags:       cloneClosedResultAuditTagList(summary.RemovedTags),
		TradeUpdated:      summary.TradeUpdated,
		AuctionUpdated:    summary.AuctionUpdated,
		TotalUpdated:      summary.TotalUpdated,
		TradeSessionIDs:   cloneClosedResultStringList(summary.TradeSessionIDs),
		AuctionListingIDs: cloneClosedResultStringList(summary.AuctionListingIDs),
	})
}

// TradeArchiveRepository 定义交易关闭归档的可恢复仓储接口。
// 它在保存接口之外补充读取能力，让运行时可以在新进程中直接恢复交易关闭结果视图。
type TradeArchiveRepository interface {
	trade.ArchiveStore
	LoadTradeArchive(sessionID string) (trade.ArchiveRecord, bool, error)
	QueryTradeArchives(query TradeArchiveQuery) (TradeArchiveQueryResult, error)
	SummarizeTradeArchives(query TradeArchiveQuery) (TradeArchiveSummary, error)
}

// ClosedAuctionListingRepository 定义拍卖关闭结果的可恢复仓储接口。
// 它让运行时在保存关闭条目的同时，也能在重启后重新读取最小关闭结果视图。
type ClosedAuctionListingRepository interface {
	auction.ClosedListingStore
	LoadClosedListing(listingID string) (auction.Listing, bool, error)
	QueryClosedListings(query ClosedAuctionListingQuery) (ClosedAuctionListingQueryResult, error)
	SummarizeClosedListings(query ClosedAuctionListingQuery) (ClosedAuctionListingSummary, error)
}

// TradeArchiveQuery 描述一次交易关闭归档查询窗口。
// 它面向恢复、GM 和运营查询，只保留玩家、状态与分页这类通用维度。
type TradeArchiveQuery struct {
	PlayerID string
	Status   trade.Status
	// CloseReason 用于按关闭原因筛选统一归档结果。
	CloseReason trade.CloseReason
	// RejectionCode 用于按结构化拒绝原因代码筛选被拒绝的交易归档。
	// 它主要服务跨进程恢复、运营筛查和补偿批量治理这类需要细分拒绝语义的场景。
	RejectionCode string
	// RejectedByPlayerID 用于按拒绝动作发起者筛选交易关闭归档。
	// 它让 GM、风控和运营能够直接排查高频主动拒绝玩家的关闭结果轨迹。
	RejectedByPlayerID string
	// AuditTag 用于按统一审计标签筛选交易关闭归档。
	// 它服务补偿、运营和人工巡检这类更偏治理侧的关闭结果批量筛查。
	AuditTag string
	// ClosedFrom 表示关闭时间下界，非零时按“>=”过滤。
	ClosedFrom time.Time
	// ClosedTo 表示关闭时间上界，非零时按“<=”过滤。
	ClosedTo time.Time
	// Cursor 表示稳定游标；设置后会从该游标之后继续读取。
	Cursor string
	Offset int
	Limit  int
}

// TradeArchiveQueryResult 表示一次交易关闭归档窗口查询结果。
// 它统一携带结果条目、总数和窗口元数据，方便后台列表直接使用。
type TradeArchiveQueryResult struct {
	Items       []trade.ArchiveRecord
	Total       int
	Offset      int
	Limit       int
	HasPrevious bool
	HasNext     bool
	// NextCursor 表示下一页稳定游标；为空表示已经到达末尾。
	NextCursor string
}

// TradeArchiveSummary 表示一次交易归档摘要统计结果。
// 它用于后台看板、巡检与审计脚本的最小汇总视图。
type TradeArchiveSummary struct {
	Total                int
	ByStatus             map[trade.Status]int
	ByCloseReason        map[trade.CloseReason]int
	ByRejectionCode      map[string]int
	ByRejectedByPlayerID map[string]int
	ByAuditTag           map[string]int
}

// MarshalJSON 固定交易归档摘要的 JSON 契约。
// 这里保证空路径下的状态分布和关闭原因分布也会输出为空对象，避免面板和巡检脚本区分 null 与空集合。
func (summary TradeArchiveSummary) MarshalJSON() ([]byte, error) {
	type jsonSummary struct {
		Total                int                       `json:"total"`
		ByStatus             map[trade.Status]int      `json:"byStatus"`
		ByCloseReason        map[trade.CloseReason]int `json:"byCloseReason"`
		ByRejectionCode      map[string]int            `json:"byRejectionCode"`
		ByRejectedByPlayerID map[string]int            `json:"byRejectedByPlayerId"`
		ByAuditTag           map[string]int            `json:"byAuditTag"`
	}
	return json.Marshal(jsonSummary{
		Total:                summary.Total,
		ByStatus:             cloneTradeArchiveSummaryStatusCounts(summary.ByStatus),
		ByCloseReason:        cloneTradeArchiveSummaryCloseReasonCounts(summary.ByCloseReason),
		ByRejectionCode:      cloneTradeArchiveSummaryRejectionCodeCounts(summary.ByRejectionCode),
		ByRejectedByPlayerID: cloneTradeArchiveSummaryRejectedByPlayerCounts(summary.ByRejectedByPlayerID),
		ByAuditTag:           cloneTradeArchiveSummaryAuditTagCounts(summary.ByAuditTag),
	})
}

// ClosedAuctionListingQuery 描述一次拍卖关闭结果查询窗口。
// 它支持按卖家、买家、市场范围和状态读取最近关闭结果，避免业务侧重复扫仓储。
type ClosedAuctionListingQuery struct {
	SellerID string
	BuyerID  string
	MarketID string
	Status   auction.Status
	// AuditTag 用于按统一审计标签筛选拍卖关闭结果。
	// 它让补偿、运营和人工巡检可以直接按治理语义筛关闭条目。
	AuditTag string
	// ClosedFrom 表示关闭时间下界，非零时按“>=”过滤。
	ClosedFrom time.Time
	// ClosedTo 表示关闭时间上界，非零时按“<=”过滤。
	ClosedTo time.Time
	// Cursor 表示稳定游标；设置后会从该游标之后继续读取。
	Cursor string
	Offset int
	Limit  int
}

// ClosedAuctionListingQueryResult 表示一次拍卖关闭结果窗口查询结果。
// 它与交易归档查询结果保持一致结构，避免上层为两套关闭结果写两份分页适配逻辑。
type ClosedAuctionListingQueryResult struct {
	Items       []auction.Listing
	Total       int
	Offset      int
	Limit       int
	HasPrevious bool
	HasNext     bool
	// NextCursor 表示下一页稳定游标；为空表示已经到达末尾。
	NextCursor string
}

// ClosedAuctionListingSummary 表示一次拍卖关闭结果摘要统计结果。
type ClosedAuctionListingSummary struct {
	Total      int
	ByStatus   map[auction.Status]int
	ByAuditTag map[string]int
}

// MarshalJSON 固定拍卖关闭结果摘要的 JSON 契约。
// 这里显式把空状态分布导出为空对象，避免统一巡检面板在空结果下拿到 null。
func (summary ClosedAuctionListingSummary) MarshalJSON() ([]byte, error) {
	type jsonSummary struct {
		Total      int                    `json:"total"`
		ByStatus   map[auction.Status]int `json:"byStatus"`
		ByAuditTag map[string]int         `json:"byAuditTag"`
	}
	return json.Marshal(jsonSummary{
		Total:      summary.Total,
		ByStatus:   cloneClosedAuctionListingSummaryStatusCounts(summary.ByStatus),
		ByAuditTag: cloneClosedAuctionListingSummaryAuditTagCounts(summary.ByAuditTag),
	})
}

// ClosedResultDashboardQuery 描述一次统一关闭结果巡检看板查询。
// 它把交易归档和拍卖关闭结果的摘要查询收敛到同一入口，方便后台按同一批条件拉取最小汇总。
type ClosedResultDashboardQuery struct {
	Trade   TradeArchiveQuery
	Auction ClosedAuctionListingQuery
}

// ClosedResultDashboardSummary 表示交易/拍卖关闭结果的统一巡检看板摘要。
// 它优先给 GM、巡检和补偿后台提供最小可读总览，而不是替代明细查询窗口。
type ClosedResultDashboardSummary struct {
	GeneratedAt        time.Time
	Trade              TradeArchiveSummary
	Auction            ClosedAuctionListingSummary
	TotalClosedResults int
	ByAuditTag         map[string]int
}

// MarshalJSON 固定交易/拍卖关闭结果统一巡检看板的 JSON 契约。
// 它把生成时间、嵌套摘要和总数都收敛成稳定字段名，方便后台与补偿脚本长期依赖。
func (summary ClosedResultDashboardSummary) MarshalJSON() ([]byte, error) {
	type jsonSummary struct {
		GeneratedAt        time.Time                   `json:"generatedAt"`
		Trade              TradeArchiveSummary         `json:"trade"`
		Auction            ClosedAuctionListingSummary `json:"auction"`
		TotalClosedResults int                         `json:"totalClosedResults"`
		ByAuditTag         map[string]int              `json:"byAuditTag"`
	}
	return json.Marshal(jsonSummary{
		GeneratedAt:        summary.GeneratedAt,
		Trade:              summary.Trade,
		Auction:            summary.Auction,
		TotalClosedResults: summary.TotalClosedResults,
		ByAuditTag:         cloneClosedResultDashboardAuditTagCounts(summary.ByAuditTag),
	})
}

func cloneTradeArchiveSummaryStatusCounts(source map[trade.Status]int) map[trade.Status]int {
	if len(source) == 0 {
		return map[trade.Status]int{}
	}
	cloned := make(map[trade.Status]int, len(source))
	for status, count := range source {
		cloned[status] = count
	}
	return cloned
}

func cloneTradeArchiveSummaryCloseReasonCounts(source map[trade.CloseReason]int) map[trade.CloseReason]int {
	if len(source) == 0 {
		return map[trade.CloseReason]int{}
	}
	cloned := make(map[trade.CloseReason]int, len(source))
	for reason, count := range source {
		cloned[reason] = count
	}
	return cloned
}

func cloneTradeArchiveSummaryRejectionCodeCounts(source map[string]int) map[string]int {
	if len(source) == 0 {
		return map[string]int{}
	}
	cloned := make(map[string]int, len(source))
	for code, count := range source {
		cloned[code] = count
	}
	return cloned
}

func cloneTradeArchiveSummaryRejectedByPlayerCounts(source map[string]int) map[string]int {
	if len(source) == 0 {
		return map[string]int{}
	}
	cloned := make(map[string]int, len(source))
	for playerID, count := range source {
		cloned[playerID] = count
	}
	return cloned
}

func cloneTradeArchiveSummaryAuditTagCounts(source map[string]int) map[string]int {
	if len(source) == 0 {
		return map[string]int{}
	}
	cloned := make(map[string]int, len(source))
	for tag, count := range source {
		cloned[tag] = count
	}
	return cloned
}

func cloneClosedAuctionListingSummaryStatusCounts(source map[auction.Status]int) map[auction.Status]int {
	if len(source) == 0 {
		return map[auction.Status]int{}
	}
	cloned := make(map[auction.Status]int, len(source))
	for status, count := range source {
		cloned[status] = count
	}
	return cloned
}

func cloneClosedAuctionListingSummaryAuditTagCounts(source map[string]int) map[string]int {
	if len(source) == 0 {
		return map[string]int{}
	}
	cloned := make(map[string]int, len(source))
	for tag, count := range source {
		cloned[tag] = count
	}
	return cloned
}

func cloneClosedResultDashboardAuditTagCounts(source map[string]int) map[string]int {
	if len(source) == 0 {
		return map[string]int{}
	}
	cloned := make(map[string]int, len(source))
	for tag, count := range source {
		cloned[tag] = count
	}
	return cloned
}

func cloneClosedResultTagBatchTrendRefreshConclusionCounts(source map[ClosedResultTagBatchTrendRefreshConclusion]int) map[ClosedResultTagBatchTrendRefreshConclusion]int {
	if len(source) == 0 {
		return map[ClosedResultTagBatchTrendRefreshConclusion]int{}
	}
	cloned := make(map[ClosedResultTagBatchTrendRefreshConclusion]int, len(source))
	for conclusion, count := range source {
		cloned[conclusion] = count
	}
	return cloned
}

func cloneClosedResultDashboardTagCounts(source []ClosedResultDashboardTagCount) []ClosedResultDashboardTagCount {
	if len(source) == 0 {
		return []ClosedResultDashboardTagCount{}
	}
	cloned := make([]ClosedResultDashboardTagCount, len(source))
	copy(cloned, source)
	return cloned
}

func cloneClosedResultTagBatchActionCounts(source []ClosedResultTagBatchActionCount) []ClosedResultTagBatchActionCount {
	if len(source) == 0 {
		return []ClosedResultTagBatchActionCount{}
	}
	cloned := make([]ClosedResultTagBatchActionCount, len(source))
	copy(cloned, source)
	return cloned
}

func cloneClosedResultTagBatchAlertThemes(source []ClosedResultTagBatchAlertTheme) []ClosedResultTagBatchAlertTheme {
	if len(source) == 0 {
		return []ClosedResultTagBatchAlertTheme{}
	}
	cloned := make([]ClosedResultTagBatchAlertTheme, len(source))
	copy(cloned, source)
	return cloned
}

func cloneClosedResultTagBatchTrendPoints(source []ClosedResultTagBatchTrendPoint) []ClosedResultTagBatchTrendPoint {
	if len(source) == 0 {
		return []ClosedResultTagBatchTrendPoint{}
	}
	cloned := make([]ClosedResultTagBatchTrendPoint, len(source))
	copy(cloned, source)
	for idx := range cloned {
		cloned[idx].AlertThemes = cloneClosedResultTagBatchAlertThemes(cloned[idx].AlertThemes)
	}
	return cloned
}

func cloneClosedResultTagBatchTrendDigests(source []ClosedResultTagBatchTrendDigest) []ClosedResultTagBatchTrendDigest {
	if len(source) == 0 {
		return []ClosedResultTagBatchTrendDigest{}
	}
	cloned := make([]ClosedResultTagBatchTrendDigest, len(source))
	copy(cloned, source)
	for idx := range cloned {
		cloned[idx].AlertThemes = cloneClosedResultTagBatchAlertThemes(cloned[idx].AlertThemes)
		cloned[idx].AddedAlertThemes = cloneClosedResultTagBatchAlertThemes(cloned[idx].AddedAlertThemes)
		cloned[idx].RemovedAlertThemes = cloneClosedResultTagBatchAlertThemes(cloned[idx].RemovedAlertThemes)
	}
	return cloned
}

func cloneClosedResultAuditTagList(source []string) []string {
	return cloneClosedResultStringList(source)
}

func cloneClosedResultStringList(source []string) []string {
	if len(source) == 0 {
		return []string{}
	}
	cloned := make([]string, len(source))
	copy(cloned, source)
	return cloned
}

type runtimeTradeArchiveStore struct {
	runtime *Runtime
}

// SaveTradeArchive 把一条已关闭交易记录写回当前运行时挂载的交易归档区。
// 默认适配器会继续走运行时持久化路径，保证补偿回放和关闭结果查询读到同一份权威数据。
func (s runtimeTradeArchiveStore) SaveTradeArchive(record trade.ArchiveRecord) error {
	if s.runtime == nil {
		return nil
	}
	return s.runtime.persistTradeArchive(record)
}

type runtimeClosedAuctionListingStore struct {
	runtime *Runtime
}

// SaveClosedListing 把一条已关闭拍卖记录写回当前运行时挂载的拍卖归档区。
// 这条入口统一承接拍卖关闭归档、补偿重放和治理查询，避免多套写入路径出现分叉。
func (s runtimeClosedAuctionListingStore) SaveClosedListing(listing auction.Listing) error {
	if s.runtime == nil {
		return nil
	}
	return s.runtime.persistClosedAuctionListing(listing)
}

// SetTradeArchiveRepository 设置交易关闭归档仓储。
// 设置后，交易服务在写关闭归档时会自动走运行时适配器，从而支持失败补偿和跨进程恢复。
func (r *Runtime) SetTradeArchiveRepository(repo TradeArchiveRepository) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tradeArchives = repo
	if r.trade == nil {
		return
	}
	if repo == nil {
		r.trade.SetArchiveStore(nil)
		return
	}
	r.trade.SetArchiveStore(runtimeTradeArchiveStore{runtime: r})
}

// TradeArchiveRepository 返回当前运行时使用的交易关闭归档仓储。
func (r *Runtime) TradeArchiveRepository() TradeArchiveRepository {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tradeArchives
}

// LoadTradeArchive 从当前配置的交易归档仓储读取一条关闭记录。
func (r *Runtime) LoadTradeArchive(sessionID string) (trade.ArchiveRecord, bool, error) {
	repo := r.TradeArchiveRepository()
	if repo == nil {
		return trade.ArchiveRecord{}, false, nil
	}
	return repo.LoadTradeArchive(sessionID)
}

// QueryTradeArchives 按窗口查询交易关闭归档。
// 这个入口让上层可以直接按玩家或状态读取最近关闭结果，而不必自己拼底层仓储筛选逻辑。
func (r *Runtime) QueryTradeArchives(query TradeArchiveQuery) (TradeArchiveQueryResult, error) {
	repo := r.TradeArchiveRepository()
	if repo == nil {
		return TradeArchiveQueryResult{}, nil
	}
	return repo.QueryTradeArchives(query)
}

// SummarizeTradeArchives 返回当前查询条件下的交易归档摘要统计。
func (r *Runtime) SummarizeTradeArchives(query TradeArchiveQuery) (TradeArchiveSummary, error) {
	repo := r.TradeArchiveRepository()
	if repo == nil {
		return TradeArchiveSummary{}, nil
	}
	return repo.SummarizeTradeArchives(query)
}

// SetClosedAuctionListingRepository 设置拍卖关闭结果仓储。
// 设置后，拍卖服务在条目关闭时会自动走运行时适配器，从而支持失败补偿和跨进程恢复。
func (r *Runtime) SetClosedAuctionListingRepository(repo ClosedAuctionListingRepository) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closedAuctionListings = repo
	if r.auction == nil {
		return
	}
	if repo == nil {
		r.auction.SetClosedListingStore(nil)
		return
	}
	r.auction.SetClosedListingStore(runtimeClosedAuctionListingStore{runtime: r})
}

// ClosedAuctionListingRepository 返回当前运行时使用的拍卖关闭结果仓储。
func (r *Runtime) ClosedAuctionListingRepository() ClosedAuctionListingRepository {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closedAuctionListings
}

// LoadClosedAuctionListing 从当前配置的拍卖关闭结果仓储读取一条关闭条目。
func (r *Runtime) LoadClosedAuctionListing(listingID string) (auction.Listing, bool, error) {
	repo := r.ClosedAuctionListingRepository()
	if repo == nil {
		return auction.Listing{}, false, nil
	}
	return repo.LoadClosedListing(listingID)
}

// QueryClosedAuctionListings 按窗口查询拍卖关闭结果。
// 业务层可直接按卖家、买家、市场和状态读取最近关闭条目，不必重复实现分页过滤。
func (r *Runtime) QueryClosedAuctionListings(query ClosedAuctionListingQuery) (ClosedAuctionListingQueryResult, error) {
	repo := r.ClosedAuctionListingRepository()
	if repo == nil {
		return ClosedAuctionListingQueryResult{}, nil
	}
	return repo.QueryClosedListings(query)
}

// SummarizeClosedAuctionListings 返回当前查询条件下的拍卖关闭结果摘要统计。
func (r *Runtime) SummarizeClosedAuctionListings(query ClosedAuctionListingQuery) (ClosedAuctionListingSummary, error) {
	repo := r.ClosedAuctionListingRepository()
	if repo == nil {
		return ClosedAuctionListingSummary{}, nil
	}
	return repo.SummarizeClosedListings(query)
}

// SummarizeClosedResultDashboard 返回交易归档与拍卖关闭结果的统一巡检看板摘要。
// 上层可以用它一次拿到两条关闭结果轨道的最小汇总，而不必自己发起两次摘要请求再拼总数。
func (r *Runtime) SummarizeClosedResultDashboard(query ClosedResultDashboardQuery) (ClosedResultDashboardSummary, error) {
	tradeSummary, err := r.SummarizeTradeArchives(query.Trade)
	if err != nil {
		return ClosedResultDashboardSummary{}, err
	}
	auctionSummary, err := r.SummarizeClosedAuctionListings(query.Auction)
	if err != nil {
		return ClosedResultDashboardSummary{}, err
	}
	return ClosedResultDashboardSummary{
		GeneratedAt:        time.Now(),
		Trade:              tradeSummary,
		Auction:            auctionSummary,
		TotalClosedResults: tradeSummary.Total + auctionSummary.Total,
		ByAuditTag:         mergeClosedResultAuditTagCounts(tradeSummary.ByAuditTag, auctionSummary.ByAuditTag),
	}, nil
}

// QueryClosedResultDashboardPreset 按轻量主题预设查询统一关闭结果巡检看板。
// 它让后台可以直接进入常用标签治理窗口，而不必每次都手工拼查询条件。
func (r *Runtime) QueryClosedResultDashboardPreset(preset ClosedResultDashboardPreset) (ClosedResultDashboardSummary, error) {
	query := closedResultDashboardPresetQuery(preset)
	return r.SummarizeClosedResultDashboard(query)
}

// SummarizeClosedResultDashboardProfile 返回统一关闭结果治理画像摘要。
// 它会基于当前关闭结果标签分布给出主治理主题和排序后的标签列表。
func (r *Runtime) SummarizeClosedResultDashboardProfile(query ClosedResultDashboardQuery) (ClosedResultDashboardProfileSummary, error) {
	summary, err := r.SummarizeClosedResultDashboard(query)
	if err != nil {
		return ClosedResultDashboardProfileSummary{}, err
	}
	top := rankedClosedResultDashboardTagCounts(summary.ByAuditTag)
	profile := ClosedResultDashboardProfileSummary{
		GeneratedAt:        summary.GeneratedAt,
		TotalClosedResults: summary.TotalClosedResults,
		TopAuditTags:       top,
	}
	if len(top) > 0 {
		profile.DominantAuditTag = top[0].Tag
		profile.DominantAuditTagCount = top[0].Count
	}
	return profile, nil
}

// AddClosedResultAuditTags 按查询窗口批量追加关闭结果标签。
// 它会对当前窗口命中的交易归档和拍卖关闭结果逐条去重追加标签，并返回本次实际改动摘要。
func (r *Runtime) AddClosedResultAuditTags(query ClosedResultDashboardQuery, tags []string) (ClosedResultTagBatchMutationSummary, error) {
	return r.mutateClosedResultAuditTags(query, tags, true)
}

// RemoveClosedResultAuditTags 按查询窗口批量移除关闭结果标签。
// 它会对当前窗口命中的交易归档和拍卖关闭结果逐条移除指定标签，并返回本次实际改动摘要。
func (r *Runtime) RemoveClosedResultAuditTags(query ClosedResultDashboardQuery, tags []string) (ClosedResultTagBatchMutationSummary, error) {
	return r.mutateClosedResultAuditTags(query, tags, false)
}

// ApplyClosedResultAuditTagBatchPreset 按预设动作批量治理关闭结果标签。
// 当前预设统一映射到“批量追加标签”，未知预设会返回空结果而不误改现有关闭结果。
func (r *Runtime) ApplyClosedResultAuditTagBatchPreset(query ClosedResultDashboardQuery, preset ClosedResultAuditTagBatchPreset) (ClosedResultTagBatchMutationSummary, error) {
	tags, ok := closedResultAuditTagBatchPresetTags(preset)
	if !ok {
		return ClosedResultTagBatchMutationSummary{GeneratedAt: time.Now()}, nil
	}
	return r.AddClosedResultAuditTags(query, tags)
}

// SummarizeClosedResultTagBatchProfile 返回关闭结果批量治理画像摘要。
// 它会对一组批量治理结果按动作方向和标签做聚合，并给出主动作与轨道总量。
func (r *Runtime) SummarizeClosedResultTagBatchProfile(summaries []ClosedResultTagBatchMutationSummary) ClosedResultTagBatchProfileSummary {
	profile := ClosedResultTagBatchProfileSummary{
		GeneratedAt:    time.Now(),
		TopActions:     []ClosedResultTagBatchActionCount{},
		AlertThemes:    []ClosedResultTagBatchAlertTheme{},
		TotalMutations: len(summaries),
	}
	if len(summaries) == 0 {
		return profile
	}

	counts := make(map[ClosedResultTagBatchActionCount]int)
	for _, summary := range summaries {
		profile.TotalUpdated += summary.TotalUpdated
		profile.TradeUpdated += summary.TradeUpdated
		profile.AuctionUpdated += summary.AuctionUpdated
		for _, tag := range normalizeClosedResultAuditTags(summary.AddedTags) {
			counts[ClosedResultTagBatchActionCount{Mode: ClosedResultTagBatchActionModeAdd, Tag: tag}] += summary.TotalUpdated
		}
		for _, tag := range normalizeClosedResultAuditTags(summary.RemovedTags) {
			counts[ClosedResultTagBatchActionCount{Mode: ClosedResultTagBatchActionModeRemove, Tag: tag}] += summary.TotalUpdated
		}
	}
	profile.TopActions = rankedClosedResultTagBatchActionCounts(counts)
	if len(profile.TopActions) > 0 {
		profile.DominantActionMode = profile.TopActions[0].Mode
		profile.DominantActionTag = profile.TopActions[0].Tag
		profile.DominantActionCount = profile.TopActions[0].Count
	}
	profile.AlertThemes = detectClosedResultTagBatchAlertThemes(profile)
	return profile
}

// ListClosedResultTagBatchLeaderboard 返回关闭结果批量治理热点动作排行榜。
// limit<=0 时返回完整排行榜；否则仅返回前 limit 条热点动作。
func (r *Runtime) ListClosedResultTagBatchLeaderboard(summaries []ClosedResultTagBatchMutationSummary, limit int) []ClosedResultTagBatchActionCount {
	leaderboard := r.SummarizeClosedResultTagBatchProfile(summaries).TopActions
	if limit <= 0 || limit >= len(leaderboard) {
		return cloneClosedResultTagBatchActionCounts(leaderboard)
	}
	return cloneClosedResultTagBatchActionCounts(leaderboard[:limit])
}

// SummarizeClosedResultTagBatchTrendWindow 返回关闭结果批量治理趋势窗口。
// limit<=0 时保留完整画像序列；否则仅保留最新 limit 个画像点。
func (r *Runtime) SummarizeClosedResultTagBatchTrendWindow(profiles []ClosedResultTagBatchProfileSummary, limit int) ClosedResultTagBatchTrendWindow {
	window := ClosedResultTagBatchTrendWindow{
		GeneratedAt: time.Now(),
		Conclusion:  ClosedResultTagBatchTrendConclusionUnchanged,
		AlertThemes: []ClosedResultTagBatchAlertTheme{},
		Points:      []ClosedResultTagBatchTrendPoint{},
	}
	if len(profiles) == 0 {
		window.Version = buildClosedResultTagBatchTrendWindowVersion(window)
		return window
	}
	if limit > 0 && len(profiles) > limit {
		profiles = profiles[len(profiles)-limit:]
	}
	window.TotalProfiles = len(profiles)
	window.Points = make([]ClosedResultTagBatchTrendPoint, 0, len(profiles))
	for _, profile := range profiles {
		window.Points = append(window.Points, ClosedResultTagBatchTrendPoint{
			GeneratedAt:         profile.GeneratedAt,
			TotalUpdated:        profile.TotalUpdated,
			DominantActionMode:  profile.DominantActionMode,
			DominantActionTag:   profile.DominantActionTag,
			DominantActionCount: profile.DominantActionCount,
			AlertThemes:         cloneClosedResultTagBatchAlertThemes(profile.AlertThemes),
		})
	}
	first := window.Points[0]
	last := window.Points[len(window.Points)-1]
	window.BaselineTotalUpdated = first.TotalUpdated
	window.LatestTotalUpdated = last.TotalUpdated
	window.BaselineDominantCount = first.DominantActionCount
	window.LatestDominantCount = last.DominantActionCount
	window.Conclusion = closedResultTagBatchTrendConclusion(window)
	window.AlertThemes = detectClosedResultTagBatchTrendAlertThemes(window)
	window.Version = buildClosedResultTagBatchTrendWindowVersion(window)
	return window
}

// CompareClosedResultTagBatchTrendWindows 返回两段趋势窗口之间的轻量对比摘要。
// 当前规则优先基于版本判定是否变化，并在趋势升级时直接给出必须刷新结论。
func (r *Runtime) CompareClosedResultTagBatchTrendWindows(before, after ClosedResultTagBatchTrendWindow) ClosedResultTagBatchTrendComparison {
	comparison := ClosedResultTagBatchTrendComparison{
		GeneratedAt:              time.Now(),
		BeforeVersion:            before.Version,
		AfterVersion:             after.Version,
		BeforeConclusion:         before.Conclusion,
		AfterConclusion:          after.Conclusion,
		Conclusion:               ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
		LatestTotalUpdatedDelta:  after.LatestTotalUpdated - before.LatestTotalUpdated,
		LatestDominantCountDelta: after.LatestDominantCount - before.LatestDominantCount,
		AddedAlertThemes:         differenceClosedResultTagBatchAlertThemes(after.AlertThemes, before.AlertThemes),
		RemovedAlertThemes:       differenceClosedResultTagBatchAlertThemes(before.AlertThemes, after.AlertThemes),
	}
	if before.Version == after.Version && before.Version != "" {
		return comparison
	}
	comparison.Changed = comparison.BeforeVersion != comparison.AfterVersion ||
		comparison.LatestTotalUpdatedDelta != 0 ||
		comparison.LatestDominantCountDelta != 0 ||
		len(comparison.AddedAlertThemes) > 0 ||
		len(comparison.RemovedAlertThemes) > 0 ||
		comparison.BeforeConclusion != comparison.AfterConclusion
	if !comparison.Changed {
		return comparison
	}
	comparison.RefreshSuggested = true
	comparison.Conclusion = ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended
	if after.Conclusion == ClosedResultTagBatchTrendConclusionUpgraded ||
		comparison.LatestTotalUpdatedDelta > 0 ||
		comparison.LatestDominantCountDelta > 0 {
		comparison.Conclusion = ClosedResultTagBatchTrendRefreshConclusionRefreshRequired
	}
	return comparison
}

// BuildClosedResultTagBatchTrendDigest 返回趋势窗口的轻量摘要简表。
// 它复用已有窗口对比逻辑，把最新窗口结论和刷新建议收敛成后台可直接消费的卡片数据。
func (r *Runtime) BuildClosedResultTagBatchTrendDigest(before, after ClosedResultTagBatchTrendWindow) ClosedResultTagBatchTrendDigest {
	comparison := r.CompareClosedResultTagBatchTrendWindows(before, after)
	version := after.Version
	if version == "" {
		version = before.Version
	}
	trendConclusion := after.Conclusion
	if trendConclusion == "" {
		trendConclusion = before.Conclusion
	}
	return ClosedResultTagBatchTrendDigest{
		GeneratedAt:         time.Now(),
		Version:             version,
		TrendConclusion:     trendConclusion,
		RefreshConclusion:   comparison.Conclusion,
		LatestTotalUpdated:  after.LatestTotalUpdated,
		LatestDominantCount: after.LatestDominantCount,
		AlertThemes:         cloneClosedResultTagBatchAlertThemes(after.AlertThemes),
		AddedAlertThemes:    cloneClosedResultTagBatchAlertThemes(comparison.AddedAlertThemes),
		RemovedAlertThemes:  cloneClosedResultTagBatchAlertThemes(comparison.RemovedAlertThemes),
	}
}

// BuildClosedResultTagBatchTrendDigestList 批量生成趋势摘要简表列表。
// 它按输入顺序逐条构建摘要卡片，避免后台每次自己循环组装和排序。
func (r *Runtime) BuildClosedResultTagBatchTrendDigestList(pairs []ClosedResultTagBatchTrendDigestWindowPair) ClosedResultTagBatchTrendDigestList {
	list := ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Items:       []ClosedResultTagBatchTrendDigest{},
	}
	if len(pairs) == 0 {
		return list
	}
	list.Total = len(pairs)
	list.Items = make([]ClosedResultTagBatchTrendDigest, 0, len(pairs))
	for _, pair := range pairs {
		list.Items = append(list.Items, r.BuildClosedResultTagBatchTrendDigest(pair.Before, pair.After))
	}
	return list
}

// FilterClosedResultTagBatchTrendDigestList 返回按条件过滤后的趋势摘要简表列表。
// 它保持输入顺序稳定，只负责刷新结论过滤、预警主题过滤、主题增量过滤和数量限制，避免后台重复二次遍历。
func (r *Runtime) FilterClosedResultTagBatchTrendDigestList(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery) ClosedResultTagBatchTrendDigestList {
	filtered := make([]ClosedResultTagBatchTrendDigest, 0, len(source.Items))
	for _, item := range source.Items {
		if query.RefreshConclusion != "" && item.RefreshConclusion != query.RefreshConclusion {
			continue
		}
		if query.AlertTheme != "" && !closedResultTagBatchDigestHasAlertTheme(item, query.AlertTheme) {
			continue
		}
		// 多主题全集过滤用于直接回答“是否同时命中多类主题”，避免上层自己做交集遍历。
		if len(query.AlertThemesAll) > 0 && !closedResultTagBatchDigestHasAllAlertThemes(item, query.AlertThemesAll) {
			continue
		}
		if query.AddedAlertTheme != "" && !closedResultTagBatchDigestHasAddedAlertTheme(item, query.AddedAlertTheme) {
			continue
		}
		if len(query.AddedAlertThemesAll) > 0 && !closedResultTagBatchDigestHasAllAddedAlertThemes(item, query.AddedAlertThemesAll) {
			continue
		}
		if query.RemovedAlertTheme != "" && !closedResultTagBatchDigestHasRemovedAlertTheme(item, query.RemovedAlertTheme) {
			continue
		}
		if len(query.RemovedAlertThemesAll) > 0 && !closedResultTagBatchDigestHasAllRemovedAlertThemes(item, query.RemovedAlertThemesAll) {
			continue
		}
		filtered = append(filtered, item)
	}
	if query.Limit > 0 && len(filtered) > query.Limit {
		filtered = filtered[:query.Limit]
	}
	return ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       len(filtered),
		Items:       cloneClosedResultTagBatchTrendDigests(filtered),
	}
}

// ExportClosedResultTagBatchTrendDigestListPollSnapshot 导出趋势摘要简表列表的轻量轮询快照。
// 它按当前列表内容直接聚合总量、刷新结论分布与首条命中版本，避免轮询层每次自己重扫完整卡片。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollSnapshot(source ClosedResultTagBatchTrendDigestList) ClosedResultTagBatchTrendDigestListPollSnapshot {
	snapshot := ClosedResultTagBatchTrendDigestListPollSnapshot{
		GeneratedAt:         time.Now(),
		ByRefreshConclusion: map[ClosedResultTagBatchTrendRefreshConclusion]int{},
	}
	if len(source.Items) == 0 {
		return snapshot
	}
	// 这里以实际列表内容为准，而不是信任外部传入的 Total，避免快照和真实 items 失真。
	snapshot.Total = len(source.Items)
	snapshot.FirstVersion = source.Items[0].Version
	snapshot.FirstRefreshConclusion = source.Items[0].RefreshConclusion
	for _, item := range source.Items {
		if item.RefreshConclusion == "" {
			continue
		}
		snapshot.ByRefreshConclusion[item.RefreshConclusion]++
	}
	return snapshot
}

// QueryClosedResultTagBatchTrendDigestListPollSnapshot 返回按条件查询后的趋势摘要简表列表轮询快照。
// 它把“过滤列表 + 导出轮询快照”收敛成一步式入口，避免轮询层和后台自己重复拼装查询流水线。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollSnapshot(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery) ClosedResultTagBatchTrendDigestListPollSnapshot {
	filtered := r.FilterClosedResultTagBatchTrendDigestList(source, query)
	return r.ExportClosedResultTagBatchTrendDigestListPollSnapshot(filtered)
}

// QueryClosedResultTagBatchTrendDigestListPollSnapshotComparison 返回按条件查询后的轮询快照对比结果。
// 它把“查询快照 + 对比基线”收敛成一步式入口，避免轮询层自己维护重复 compare 流水线。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollSnapshotComparison(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, before ClosedResultTagBatchTrendDigestListPollSnapshot) ClosedResultTagBatchTrendDigestListPollSnapshotComparison {
	after := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	return r.CompareClosedResultTagBatchTrendDigestListPollSnapshots(before, after)
}

// CompareClosedResultTagBatchTrendDigestListPollSnapshots 比较两份趋势摘要简表列表轮询快照。
// 它让轮询缓存和后台卡片直接判断总量、首条命中与刷新结论分布是否变化，而不必自行逐字段比对。
func (r *Runtime) CompareClosedResultTagBatchTrendDigestListPollSnapshots(before, after ClosedResultTagBatchTrendDigestListPollSnapshot) ClosedResultTagBatchTrendDigestListPollSnapshotComparison {
	comparison := ClosedResultTagBatchTrendDigestListPollSnapshotComparison{
		Conclusion:                   ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionUnchanged,
		BeforeTotal:                  before.Total,
		AfterTotal:                   after.Total,
		BeforeFirstVersion:           before.FirstVersion,
		AfterFirstVersion:            after.FirstVersion,
		BeforeFirstRefreshConclusion: before.FirstRefreshConclusion,
		AfterFirstRefreshConclusion:  after.FirstRefreshConclusion,
		BeforeByRefreshConclusion:    cloneClosedResultTagBatchTrendRefreshConclusionCounts(before.ByRefreshConclusion),
		AfterByRefreshConclusion:     cloneClosedResultTagBatchTrendRefreshConclusionCounts(after.ByRefreshConclusion),
	}
	comparison.TotalChanged = before.Total != after.Total
	comparison.FirstVersionChanged = before.FirstVersion != after.FirstVersion
	comparison.FirstRefreshConclusionChanged = before.FirstRefreshConclusion != after.FirstRefreshConclusion
	comparison.RefreshDistributionChanged = !closedResultTagBatchTrendRefreshConclusionCountsEqual(before.ByRefreshConclusion, after.ByRefreshConclusion)

	changeCount := 0
	if comparison.TotalChanged {
		changeCount++
	}
	if comparison.FirstVersionChanged {
		changeCount++
	}
	if comparison.FirstRefreshConclusionChanged {
		changeCount++
	}
	if comparison.RefreshDistributionChanged {
		changeCount++
	}
	comparison.Changed = changeCount > 0

	switch {
	case changeCount == 0:
		comparison.Conclusion = ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionUnchanged
	case changeCount > 1:
		comparison.Conclusion = ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionMixedChanged
	case comparison.TotalChanged:
		comparison.Conclusion = ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionTotalChanged
	case comparison.FirstVersionChanged:
		comparison.Conclusion = ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionFirstVersionChanged
	case comparison.FirstRefreshConclusionChanged:
		comparison.Conclusion = ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionFirstRefreshConclusionChanged
	default:
		comparison.Conclusion = ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionRefreshDistributionChanged
	}
	return comparison
}

// ExportClosedResultTagBatchTrendDigestListPollRefreshSuggestion 导出轮询快照对比后的轻量刷新建议。
// 它把轮询层最关心的变化结论收敛成稳定刷新语义，避免上层每次自己解释 compare 结果。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollRefreshSuggestion(before, after ClosedResultTagBatchTrendDigestListPollSnapshot) ClosedResultTagBatchTrendDigestListPollRefreshSuggestion {
	comparison := r.CompareClosedResultTagBatchTrendDigestListPollSnapshots(before, after)
	suggestion := ClosedResultTagBatchTrendDigestListPollRefreshSuggestion{
		Changed:                      comparison.Changed,
		Conclusion:                   ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
		ComparisonConclusion:         comparison.Conclusion,
		BeforeTotal:                  comparison.BeforeTotal,
		AfterTotal:                   comparison.AfterTotal,
		BeforeFirstVersion:           comparison.BeforeFirstVersion,
		AfterFirstVersion:            comparison.AfterFirstVersion,
		BeforeFirstRefreshConclusion: comparison.BeforeFirstRefreshConclusion,
		AfterFirstRefreshConclusion:  comparison.AfterFirstRefreshConclusion,
	}
	if !comparison.Changed {
		return suggestion
	}
	suggestion.RefreshSuggested = true
	suggestion.Conclusion = ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended
	// 首条命中版本或首条刷新结论变化通常意味着看板主卡片语义已切换，直接升级为必须刷新。
	if comparison.FirstVersionChanged || comparison.FirstRefreshConclusionChanged {
		suggestion.Conclusion = ClosedResultTagBatchTrendRefreshConclusionRefreshRequired
	}
	return suggestion
}

// QueryClosedResultTagBatchTrendDigestListPollRefreshSuggestion 返回按条件查询后的轮询快照刷新建议。
// 它把“查询快照 + 对比基线 + 导出刷新建议”合成一步式入口，避免轮询层自己维护重复样板代码。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollRefreshSuggestion(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, before ClosedResultTagBatchTrendDigestListPollSnapshot) ClosedResultTagBatchTrendDigestListPollRefreshSuggestion {
	after := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	return r.ExportClosedResultTagBatchTrendDigestListPollRefreshSuggestion(before, after)
}

// QueryClosedResultTagBatchTrendDigestListPollReport 返回按条件查询后的统一轮询报告。
// 它把“查询快照 + 快照对比 + 刷新建议”合并成一步式入口，避免轮询层自己维护三段式样板逻辑。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReport(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, before ClosedResultTagBatchTrendDigestListPollSnapshot) ClosedResultTagBatchTrendDigestListPollReport {
	after := r.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	report := ClosedResultTagBatchTrendDigestListPollReport{
		Snapshot:   after,
		Comparison: r.CompareClosedResultTagBatchTrendDigestListPollSnapshots(before, after),
		Suggestion: r.ExportClosedResultTagBatchTrendDigestListPollRefreshSuggestion(before, after),
	}
	report.Version = buildClosedResultTagBatchTrendDigestListPollReportVersion(report)
	return report
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersions 比较两份统一轮询查询报告的版本变化。
// 它让缓存轮询层直接判断报告版本是否变化，而不必自己拆版本字段并补默认结论。
func (r *Runtime) CompareClosedResultTagBatchTrendDigestListPollReportVersions(before, after ClosedResultTagBatchTrendDigestListPollReport) ClosedResultTagBatchTrendDigestListPollReportVersionComparison {
	comparison := ClosedResultTagBatchTrendDigestListPollReportVersionComparison{
		Conclusion:    ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionUnchanged,
		BeforeVersion: before.Version,
		AfterVersion:  after.Version,
	}
	comparison.VersionChanged = before.Version != after.Version
	comparison.Changed = comparison.VersionChanged
	if comparison.VersionChanged {
		comparison.Conclusion = ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged
	}
	return comparison
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionComparison 返回按条件查询后的统一轮询查询报告版本对比结果。
// 它把“查询报告 + 版本对比”收敛成一步式入口，避免轮询层自己先生成报告再做 compare。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionComparison(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport) ClosedResultTagBatchTrendDigestListPollReportVersionComparison {
	afterReport := r.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	return r.CompareClosedResultTagBatchTrendDigestListPollReportVersions(beforeReport, afterReport)
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersions 比较两份统一版本刷新建议报告的版本变化。
// 它让缓存轮询层直接判断统一版本刷新建议报告版本是否变化，而不必自己拆版本字段并补默认结论。
func (r *Runtime) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersions(before, after ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison {
	comparison := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: before.Version,
		AfterVersion:  after.Version,
	}
	comparison.VersionChanged = before.Version != after.Version
	comparison.Changed = comparison.VersionChanged
	if comparison.VersionChanged {
		comparison.Conclusion = ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged
	}
	return comparison
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison 返回按条件查询后的统一版本刷新建议报告版本对比结果。
// 它把“查询统一版本刷新建议报告 + 版本对比”收敛成一步式入口，避免轮询层自己先查报告再 compare。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison {
	afterRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	return r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersions(beforeRefreshRefreshReport, afterRefreshRefreshReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 从统一版本刷新建议报告版本对比结果导出刷新建议。
// 它把统一版本刷新建议报告的版本对比结论收敛成稳定刷新语义，方便已经拿到 compare 结果的调用方直接复用。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	suggestion := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion{
		Changed:              comparison.Changed,
		Conclusion:           ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
		ComparisonConclusion: comparison.Conclusion,
		BeforeVersion:        comparison.BeforeVersion,
		AfterVersion:         comparison.AfterVersion,
	}
	if !comparison.Changed {
		return suggestion
	}
	suggestion.RefreshSuggested = true
	suggestion.Conclusion = ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended
	return suggestion
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 返回按条件查询后的统一版本刷新建议报告版本刷新建议。
// 它把“查询统一版本刷新建议报告版本对比 + 导出刷新建议”收敛成一步式入口，避免轮询层自己解释版本变化结果。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport)
	return r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 从统一版本刷新建议报告版本对比结果导出刷新建议报告。
// 它把 compare 和 suggestion 收敛到同一返回值，方便轮询层一步消费完整版本刷新语义。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	report := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{
		Comparison: comparison,
		Suggestion: r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison),
	}
	report.Version = buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report)
	return report
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions 比较两份统一版本刷新建议报告版本刷新建议报告的版本变化。
// 它让缓存轮询层直接判断统一版本刷新建议报告版本刷新建议报告版本是否变化，而不必自己拆版本字段并补默认结论。
func (r *Runtime) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	comparison := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: before.Version,
		AfterVersion:  after.Version,
	}
	comparison.VersionChanged = before.Version != after.Version
	comparison.Changed = comparison.VersionChanged
	if comparison.VersionChanged {
		comparison.Conclusion = ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged
	}
	return comparison
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 返回按条件查询后的统一版本刷新建议报告版本刷新建议报告版本对比结果。
// 它把“查询统一版本刷新建议报告版本刷新建议报告 + 版本对比”收敛成一步式入口，避免轮询层自己先导出报告再 compare。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	afterRefreshRefreshRefreshReport := r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	return r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(beforeRefreshRefreshRefreshReport, afterRefreshRefreshRefreshReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 从统一版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议。
// 它把统一版本刷新建议报告版本刷新建议报告的版本对比结论收敛成稳定刷新语义，方便已经拿到 compare 结果的调用方直接复用。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	suggestion := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion{
		Changed:              comparison.Changed,
		Conclusion:           ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
		ComparisonConclusion: comparison.Conclusion,
		BeforeVersion:        comparison.BeforeVersion,
		AfterVersion:         comparison.AfterVersion,
	}
	if !comparison.Changed {
		return suggestion
	}
	suggestion.RefreshSuggested = true
	suggestion.Conclusion = ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended
	return suggestion
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 返回按条件查询后的统一版本刷新建议报告版本刷新建议报告版本刷新建议。
// 它把“查询统一版本刷新建议报告版本刷新建议报告版本对比 + 导出刷新建议”收敛成一步式入口，避免轮询层自己解释版本变化结果。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
	return r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 从统一版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议报告。
// 它把 compare 和 suggestion 收敛到同一返回值，方便轮询层一步消费完整版本刷新语义。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	report := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{
		Comparison: comparison,
		Suggestion: r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison),
	}
	report.Version = buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report)
	return report
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 返回按条件查询后的统一版本刷新建议报告版本刷新建议报告版本刷新建议报告。
// 它把“查询统一版本刷新建议报告版本刷新建议报告版本刷新建议 + 导出刷新建议报告”收敛成一步式入口，避免轮询层自己先查 suggestion 再拼 report。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
	return r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions 比较两份统一版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本变化。
// 它让缓存轮询层直接判断统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本是否变化，而不必自己拆版本字段并补默认结论。
func (r *Runtime) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	comparison := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: before.Version,
		AfterVersion:  after.Version,
	}
	comparison.VersionChanged = before.Version != after.Version
	comparison.Changed = comparison.VersionChanged
	if comparison.VersionChanged {
		comparison.Conclusion = ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged
	}
	return comparison
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 返回按条件查询后的统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果。
// 它把“查询统一版本刷新建议报告版本刷新建议报告版本刷新建议报告 + 版本对比”收敛成一步式入口，避免轮询层自己先导出报告再 compare。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	afterRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
	)
	return r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(
		beforeRefreshRefreshRefreshRefreshReport,
		afterRefreshRefreshRefreshRefreshReport,
	)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 从统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议。
// 它把统一版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本对比结论收敛成稳定刷新语义，方便已经拿到 compare 结果的调用方直接复用。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	suggestion := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion{
		Changed:              comparison.Changed,
		Conclusion:           ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
		ComparisonConclusion: comparison.Conclusion,
		BeforeVersion:        comparison.BeforeVersion,
		AfterVersion:         comparison.AfterVersion,
	}
	if !comparison.Changed {
		return suggestion
	}
	suggestion.RefreshSuggested = true
	suggestion.Conclusion = ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended
	return suggestion
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 返回按条件查询后的统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议。
// 它把“查询统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比 + 导出刷新建议”收敛成一步式入口，避免轮询层自己解释版本变化结果。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
	)
	return r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 从统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议报告。
// 它把 compare 和 suggestion 收敛到同一返回值，方便轮询层一步消费完整版本刷新语义。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	report := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{
		Comparison: comparison,
		Suggestion: r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison),
	}
	report.Version = buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report)
	return report
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 返回按条件查询后的统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告。
// 它把“查询统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议 + 导出刷新建议报告”收敛成一步式入口，避免轮询层自己先查 suggestion 再拼 report。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
	)
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
	)
	report := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{
		Comparison: comparison,
		Suggestion: suggestion,
	}
	report.Version = buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report)
	return report
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions 比较两份统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本变化。
// 它让缓存轮询层直接判断统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本是否变化，而不必自己拆版本字段并补默认结论。
func (r *Runtime) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	comparison := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: before.Version,
		AfterVersion:  after.Version,
	}
	comparison.VersionChanged = before.Version != after.Version
	comparison.Changed = comparison.VersionChanged
	if comparison.VersionChanged {
		comparison.Conclusion = ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged
	}
	return comparison
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 返回按条件查询后的统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果。
// 它把“查询统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告 + 版本对比”收敛成一步式入口，避免轮询层自己先导出报告再 compare。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	afterRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
	)
	return r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(
		beforeRefreshRefreshRefreshRefreshRefreshReport,
		afterRefreshRefreshRefreshRefreshRefreshReport,
	)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 从统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议。
// 它把统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本对比结论收敛成稳定刷新语义，方便已经拿到 compare 结果的调用方直接复用。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	suggestion := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion{
		Changed:              comparison.Changed,
		Conclusion:           ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
		ComparisonConclusion: comparison.Conclusion,
		BeforeVersion:        comparison.BeforeVersion,
		AfterVersion:         comparison.AfterVersion,
	}
	if !comparison.Changed {
		return suggestion
	}
	suggestion.RefreshSuggested = true
	suggestion.Conclusion = ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended
	return suggestion
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 返回按条件查询后的统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议。
// 它把“查询统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比 + 导出刷新建议”收敛成一步式入口，避免轮询层自己解释版本变化结果。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshReport,
	)
	return r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 从统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议报告。
// 它把 compare 和 suggestion 收敛到同一返回值，方便轮询层一步消费完整版本刷新语义。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	report := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{
		Comparison: comparison,
		Suggestion: r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison),
	}
	report.Version = buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report)
	return report
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 返回按条件查询后的统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告。
// 它把“查询统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议 + 导出刷新建议报告”收敛成一步式入口，避免轮询层自己先查 suggestion 再拼 report。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshReport,
	)
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshReport,
	)
	report := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{
		Comparison: comparison,
		Suggestion: suggestion,
	}
	report.Version = buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report)
	return report
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions 比较两份统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本变化。
// 它让缓存轮询层直接判断统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本是否变化，而不必自己拆版本字段并补默认结论。
func (r *Runtime) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	comparison := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: before.Version,
		AfterVersion:  after.Version,
	}
	comparison.VersionChanged = before.Version != after.Version
	comparison.Changed = comparison.VersionChanged
	if comparison.VersionChanged {
		comparison.Conclusion = ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged
	}
	return comparison
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 返回按条件查询后的统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果。
// 它把“查询统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告 + 版本对比”收敛成一步式入口，避免轮询层自己先导出报告再 compare。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	afterRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshReport,
	)
	return r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(
		beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
		afterRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 从统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议。
// 它把统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本对比结论收敛成稳定刷新语义，方便已经拿到 compare 结果的调用方直接复用。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	suggestion := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion{
		Changed:              comparison.Changed,
		Conclusion:           ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
		ComparisonConclusion: comparison.Conclusion,
		BeforeVersion:        comparison.BeforeVersion,
		AfterVersion:         comparison.AfterVersion,
	}
	if !comparison.Changed {
		return suggestion
	}
	suggestion.RefreshSuggested = true
	suggestion.Conclusion = ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended
	return suggestion
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 返回按条件查询后的统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议。
// 它把“查询统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比 + 导出刷新建议”收敛成一步式入口，避免轮询层自己解释版本变化结果。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	return r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 从统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议报告。
// 它把最深层 compare 和 suggestion 收敛到同一返回值，方便轮询层一步消费更深层完整版本刷新语义。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	report := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{
		Comparison: comparison,
		Suggestion: r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison),
	}
	report.Version = buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report)
	return report
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 返回按条件查询后的统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告版本刷新建议报告。
// 它把“查询最深层版本刷新建议 + 导出最深层刷新建议报告”收敛成一步式入口，避免轮询层自己先查 suggestion 再拼 report。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	report := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{
		Comparison: comparison,
		Suggestion: suggestion,
	}
	report.Version = buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report)
	return report
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions 比较两份最深层统一版本刷新建议报告的版本变化。
// 它让缓存轮询层直接判断最深层统一版本刷新建议报告版本是否变化，而不必自己拆 version 字段并补默认结论。
func (r *Runtime) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	comparison := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: before.Version,
		AfterVersion:  after.Version,
	}
	comparison.VersionChanged = before.Version != after.Version
	comparison.Changed = comparison.VersionChanged
	if comparison.VersionChanged {
		comparison.Conclusion = ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged
	}
	return comparison
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 返回按条件查询后的最深层统一版本刷新建议报告版本对比结果。
// 它把“查询最深层统一版本刷新建议报告 + 版本对比”收敛成一步式入口，避免轮询层自己先导出报告再 compare。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	afterRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	return r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(
		beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
		afterRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 从最深层统一版本刷新建议报告版本对比结果导出刷新建议。
// 它把最深层统一版本刷新建议报告的版本对比结论收敛成稳定刷新语义，方便已经拿到 compare 结果的调用方直接复用。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	suggestion := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion{
		Changed:              comparison.Changed,
		Conclusion:           ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
		ComparisonConclusion: comparison.Conclusion,
		BeforeVersion:        comparison.BeforeVersion,
		AfterVersion:         comparison.AfterVersion,
	}
	if !comparison.Changed {
		return suggestion
	}
	suggestion.RefreshSuggested = true
	suggestion.Conclusion = ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended
	return suggestion
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 返回按条件查询后的最深层统一版本刷新建议。
// 它把“查询最深层统一版本刷新建议报告版本对比 + 导出刷新建议”收敛成一步式入口，避免轮询层自己解释版本变化结果。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	return r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 从最深层统一版本刷新建议报告版本对比结果导出刷新建议报告。
// 它把最深层 compare 和 suggestion 收敛到同一返回值，方便轮询层一步消费最深层完整版本刷新语义。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	report := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{
		Comparison: comparison,
		Suggestion: r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison),
	}
	report.Version = buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report)
	return report
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 返回按条件查询后的最深层统一版本刷新建议报告版本刷新建议报告。
// 它把“查询最深层统一版本刷新建议 + 导出最深层刷新建议报告”收敛成一步式入口，避免轮询层自己先查 suggestion 再拼 report。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	report := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{
		Comparison: comparison,
		Suggestion: suggestion,
	}
	report.Version = buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report)
	return report
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions 比较两份最深层统一版本刷新建议报告版本刷新建议报告的版本变化。
// 它让缓存轮询层直接判断最深层统一版本刷新建议报告版本刷新建议报告版本是否变化，而不必自己拆 version 字段并补默认结论。
func (r *Runtime) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	comparison := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: before.Version,
		AfterVersion:  after.Version,
	}
	comparison.VersionChanged = before.Version != after.Version
	comparison.Changed = comparison.VersionChanged
	if comparison.VersionChanged {
		comparison.Conclusion = ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged
	}
	return comparison
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 返回按条件查询后的最深层统一版本刷新建议报告版本刷新建议报告版本对比结果。
// 它把“查询最深层统一版本刷新建议报告版本刷新建议报告 + 版本对比”收敛成一步式入口，避免轮询层自己先导出报告再 compare。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	afterRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	return r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(
		beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
		afterRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 从最深层统一版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议。
// 它把最深层统一版本刷新建议报告版本刷新建议报告的版本对比结论收敛成稳定刷新语义，方便已经拿到 compare 结果的调用方直接复用。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	suggestion := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion{
		Changed:              comparison.Changed,
		Conclusion:           ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
		ComparisonConclusion: comparison.Conclusion,
		BeforeVersion:        comparison.BeforeVersion,
		AfterVersion:         comparison.AfterVersion,
	}
	if !comparison.Changed {
		return suggestion
	}
	suggestion.RefreshSuggested = true
	suggestion.Conclusion = ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended
	return suggestion
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion 返回按条件查询后的最深层统一版本刷新建议报告版本刷新建议。
// 它把“查询最深层统一版本刷新建议报告版本刷新建议报告版本对比 + 导出刷新建议”收敛成一步式入口，避免轮询层自己解释版本变化结果。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion {
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	return r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 从最深层统一版本刷新建议报告版本刷新建议报告版本对比结果导出刷新建议报告。
// 它把最深层统一版本刷新建议报告版本刷新建议报告的 compare 和 suggestion 收敛到同一返回值，方便轮询层一步消费更深层完整版本刷新语义。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	report := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{
		Comparison: comparison,
		Suggestion: r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(comparison),
	}
	report.Version = buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report)
	return report
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport 返回按条件查询后的最深层统一版本刷新建议报告版本刷新建议报告版本刷新建议报告。
// 它把“查询最深层统一版本刷新建议报告版本刷新建议 + 导出更深层刷新建议报告”收敛成一步式入口，避免轮询层自己先查 suggestion 再拼 report。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport {
	suggestion := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	report := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{
		Comparison: comparison,
		Suggestion: suggestion,
	}
	report.Version = buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report)
	return report
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions 比较两份最深层统一版本刷新建议报告版本刷新建议报告版本刷新建议报告的版本变化。
// 它让缓存轮询层直接判断最深层统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本是否变化，而不必自己拆 version 字段并补默认结论。
func (r *Runtime) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	comparison := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: before.Version,
		AfterVersion:  after.Version,
	}
	comparison.VersionChanged = before.Version != after.Version
	comparison.Changed = comparison.VersionChanged
	if comparison.VersionChanged {
		comparison.Conclusion = ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged
	}
	return comparison
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison 返回按条件查询后的最深层统一版本刷新建议报告版本刷新建议报告版本刷新建议报告版本对比结果。
// 它把“查询最深层统一版本刷新建议报告版本刷新建议报告版本刷新建议报告 + 版本对比”收敛成一步式入口，避免轮询层自己先导出报告再 compare。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport, beforeRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison {
	afterRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source,
		query,
		beforeSnapshot,
		beforeReport,
		beforeRefreshReport,
		beforeRefreshRefreshReport,
		beforeRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
		beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	return r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(
		beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
		afterRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
}

// CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersions 比较两份统一刷新建议报告的版本变化。
// 它让缓存轮询层直接判断统一刷新建议报告版本是否变化，而不必自己拆版本字段并补默认结论。
func (r *Runtime) CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersions(before, after ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison {
	comparison := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison{
		Conclusion:    ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: before.Version,
		AfterVersion:  after.Version,
	}
	comparison.VersionChanged = before.Version != after.Version
	comparison.Changed = comparison.VersionChanged
	if comparison.VersionChanged {
		comparison.Conclusion = ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged
	}
	return comparison
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison 返回按条件查询后的统一刷新建议报告版本对比结果。
// 它把“查询统一刷新建议报告 + 版本对比”收敛成一步式入口，避免轮询层自己先查报告再 compare。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison {
	afterRefreshReport := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	return r.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersions(beforeRefreshReport, afterRefreshReport)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion 从统一刷新建议报告版本对比结果导出刷新建议。
// 它把统一刷新建议报告的版本对比结论收敛成稳定刷新语义，方便已经拿到 compare 结果的调用方直接复用。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion(comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion {
	suggestion := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion{
		Changed:              comparison.Changed,
		Conclusion:           ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
		ComparisonConclusion: comparison.Conclusion,
		BeforeVersion:        comparison.BeforeVersion,
		AfterVersion:         comparison.AfterVersion,
	}
	if !comparison.Changed {
		return suggestion
	}
	suggestion.RefreshSuggested = true
	suggestion.Conclusion = ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended
	return suggestion
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport 从统一刷新建议报告版本对比结果导出刷新建议报告。
// 它把 compare 和 suggestion 收敛到同一返回值，方便轮询层一步消费完整版本刷新语义。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(comparison ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport {
	report := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{
		Comparison: comparison,
		Suggestion: r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion(comparison),
	}
	report.Version = buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersion(report)
	return report
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport 返回按条件查询后的统一刷新建议报告版本刷新建议报告。
// 它把“查询统一刷新建议报告版本对比 + 导出统一版本刷新建议报告”收敛成一步式入口，避免轮询层自己串 compare 与 report。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport {
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	return r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(comparison)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion 返回按条件查询后的统一刷新建议报告版本刷新建议。
// 它把“查询统一刷新建议报告版本对比 + 导出刷新建议”收敛成一步式入口，避免轮询层自己解释版本变化结果。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport, beforeRefreshReport ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion {
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	return r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion(comparison)
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion 从统一轮询查询报告版本对比结果导出刷新建议。
// 它把版本对比结论收敛成稳定刷新语义，方便已经拿到 compare 结果的调用方直接复用。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion(comparison ClosedResultTagBatchTrendDigestListPollReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion {
	suggestion := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion{
		Changed:              comparison.Changed,
		Conclusion:           ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
		ComparisonConclusion: comparison.Conclusion,
		BeforeVersion:        comparison.BeforeVersion,
		AfterVersion:         comparison.AfterVersion,
	}
	if !comparison.Changed {
		return suggestion
	}
	suggestion.RefreshSuggested = true
	suggestion.Conclusion = ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended
	return suggestion
}

// ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport 从统一轮询查询报告版本对比结果导出刷新建议报告。
// 它把 compare 和 suggestion 收敛到同一返回值，方便轮询层一步消费完整版本刷新语义。
func (r *Runtime) ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(comparison ClosedResultTagBatchTrendDigestListPollReportVersionComparison) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport {
	report := ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{
		Comparison: comparison,
		Suggestion: r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion(comparison),
	}
	report.Version = buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersion(report)
	return report
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport 返回按条件查询后的统一轮询查询报告版本对比刷新建议报告。
// 它把“查询版本对比 + 导出统一报告”收敛成一步式入口，避免轮询层自己维护 compare 与 suggestion 的拼装逻辑。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport {
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionComparison(source, query, beforeSnapshot, beforeReport)
	return r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(comparison)
}

// QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion 返回按条件查询后的统一轮询查询报告版本刷新建议。
// 它把“查询版本对比 + 导出刷新建议”收敛成一步式入口，避免轮询层自己解释版本变化结果。
func (r *Runtime) QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion(source ClosedResultTagBatchTrendDigestList, query ClosedResultTagBatchTrendDigestListQuery, beforeSnapshot ClosedResultTagBatchTrendDigestListPollSnapshot, beforeReport ClosedResultTagBatchTrendDigestListPollReport) ClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion {
	comparison := r.QueryClosedResultTagBatchTrendDigestListPollReportVersionComparison(source, query, beforeSnapshot, beforeReport)
	return r.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion(comparison)
}

func closedResultTagBatchDigestHasAlertTheme(digest ClosedResultTagBatchTrendDigest, target ClosedResultTagBatchAlertTheme) bool {
	for _, theme := range digest.AlertThemes {
		if theme == target {
			return true
		}
	}
	return false
}

func closedResultTagBatchDigestHasAllAlertThemes(digest ClosedResultTagBatchTrendDigest, targets []ClosedResultTagBatchAlertTheme) bool {
	for _, target := range targets {
		if target == "" {
			continue
		}
		if !closedResultTagBatchDigestHasAlertTheme(digest, target) {
			return false
		}
	}
	return true
}

func closedResultTagBatchDigestHasAddedAlertTheme(digest ClosedResultTagBatchTrendDigest, target ClosedResultTagBatchAlertTheme) bool {
	for _, theme := range digest.AddedAlertThemes {
		if theme == target {
			return true
		}
	}
	return false
}

func closedResultTagBatchDigestHasAllAddedAlertThemes(digest ClosedResultTagBatchTrendDigest, targets []ClosedResultTagBatchAlertTheme) bool {
	for _, target := range targets {
		if target == "" {
			continue
		}
		if !closedResultTagBatchDigestHasAddedAlertTheme(digest, target) {
			return false
		}
	}
	return true
}

func closedResultTagBatchDigestHasRemovedAlertTheme(digest ClosedResultTagBatchTrendDigest, target ClosedResultTagBatchAlertTheme) bool {
	for _, theme := range digest.RemovedAlertThemes {
		if theme == target {
			return true
		}
	}
	return false
}

func closedResultTagBatchDigestHasAllRemovedAlertThemes(digest ClosedResultTagBatchTrendDigest, targets []ClosedResultTagBatchAlertTheme) bool {
	for _, target := range targets {
		if target == "" {
			continue
		}
		if !closedResultTagBatchDigestHasRemovedAlertTheme(digest, target) {
			return false
		}
	}
	return true
}

func closedResultTagBatchTrendRefreshConclusionCountsEqual(
	left map[ClosedResultTagBatchTrendRefreshConclusion]int,
	right map[ClosedResultTagBatchTrendRefreshConclusion]int,
) bool {
	if len(left) != len(right) {
		return false
	}
	for conclusion, count := range left {
		if right[conclusion] != count {
			return false
		}
	}
	return true
}

func closedResultDashboardPresetQuery(preset ClosedResultDashboardPreset) ClosedResultDashboardQuery {
	switch preset {
	case ClosedResultDashboardPresetManualReview:
		return ClosedResultDashboardQuery{
			Trade:   TradeArchiveQuery{AuditTag: string(ClosedResultDashboardPresetManualReview)},
			Auction: ClosedAuctionListingQuery{AuditTag: string(ClosedResultDashboardPresetManualReview)},
		}
	case ClosedResultDashboardPresetNeedsCompensation:
		return ClosedResultDashboardQuery{
			Trade:   TradeArchiveQuery{AuditTag: string(ClosedResultDashboardPresetNeedsCompensation)},
			Auction: ClosedAuctionListingQuery{AuditTag: string(ClosedResultDashboardPresetNeedsCompensation)},
		}
	default:
		return ClosedResultDashboardQuery{}
	}
}

func rankedClosedResultDashboardTagCounts(counts map[string]int) []ClosedResultDashboardTagCount {
	if len(counts) == 0 {
		return []ClosedResultDashboardTagCount{}
	}
	out := make([]ClosedResultDashboardTagCount, 0, len(counts))
	for tag, count := range counts {
		if tag == "" || count <= 0 {
			continue
		}
		out = append(out, ClosedResultDashboardTagCount{Tag: tag, Count: count})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Tag < out[j].Tag
	})
	return out
}

func rankedClosedResultTagBatchActionCounts(counts map[ClosedResultTagBatchActionCount]int) []ClosedResultTagBatchActionCount {
	if len(counts) == 0 {
		return []ClosedResultTagBatchActionCount{}
	}
	out := make([]ClosedResultTagBatchActionCount, 0, len(counts))
	for action, count := range counts {
		if action.Tag == "" || count <= 0 {
			continue
		}
		out = append(out, ClosedResultTagBatchActionCount{
			Mode:  action.Mode,
			Tag:   action.Tag,
			Count: count,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		if out[i].Mode != out[j].Mode {
			return out[i].Mode < out[j].Mode
		}
		return out[i].Tag < out[j].Tag
	})
	return out
}

func detectClosedResultTagBatchAlertThemes(profile ClosedResultTagBatchProfileSummary) []ClosedResultTagBatchAlertTheme {
	themes := make([]ClosedResultTagBatchAlertTheme, 0, 4)
	if profile.DominantActionTag != "" {
		themes = append(themes, closedResultTagBatchDominantHotspotTheme(profile.DominantActionTag))
	}
	switch profile.DominantActionMode {
	case ClosedResultTagBatchActionModeAdd:
		themes = append(themes, ClosedResultTagBatchAlertThemeAddWave)
	case ClosedResultTagBatchActionModeRemove:
		themes = append(themes, ClosedResultTagBatchAlertThemeRemoveWave)
	}
	switch {
	case profile.TradeUpdated > profile.AuctionUpdated:
		themes = append(themes, ClosedResultTagBatchAlertThemeTradePressure)
	case profile.AuctionUpdated > profile.TradeUpdated:
		themes = append(themes, ClosedResultTagBatchAlertThemeAuctionPressure)
	}
	if profile.TotalUpdated >= maxInt(4, profile.TotalMutations+2) {
		themes = append(themes, ClosedResultTagBatchAlertThemeBulkUpdateWave)
	}
	return themes
}

func detectClosedResultTagBatchTrendAlertThemes(window ClosedResultTagBatchTrendWindow) []ClosedResultTagBatchAlertTheme {
	themes := make([]ClosedResultTagBatchAlertTheme, 0, 6)
	switch window.Conclusion {
	case ClosedResultTagBatchTrendConclusionUpgraded:
		themes = append(themes, ClosedResultTagBatchAlertThemeTrendUpgraded)
	case ClosedResultTagBatchTrendConclusionDowngraded:
		themes = append(themes, ClosedResultTagBatchAlertThemeTrendDowngraded)
	default:
		themes = append(themes, ClosedResultTagBatchAlertThemeTrendUnchanged)
	}
	if len(window.Points) == 0 {
		return themes
	}
	themes = append(themes, window.Points[len(window.Points)-1].AlertThemes...)
	return normalizeClosedResultTagBatchAlertThemes(themes)
}

func closedResultTagBatchDominantHotspotTheme(tag string) ClosedResultTagBatchAlertTheme {
	switch tag {
	case string(ClosedResultAuditTagBatchPresetManualReview):
		return ClosedResultTagBatchAlertThemeManualReviewHotspot
	case string(ClosedResultAuditTagBatchPresetNeedsCompensation):
		return ClosedResultTagBatchAlertThemeNeedsCompensationHotspot
	case string(ClosedResultAuditTagBatchPresetTaxed):
		return ClosedResultTagBatchAlertThemeTaxedHotspot
	default:
		return ClosedResultTagBatchAlertTheme(tag + "_hotspot")
	}
}

func maxInt(left, right int) int {
	if left > right {
		return left
	}
	return right
}

func normalizeClosedResultTagBatchAlertThemes(themes []ClosedResultTagBatchAlertTheme) []ClosedResultTagBatchAlertTheme {
	if len(themes) == 0 {
		return nil
	}
	seen := make(map[ClosedResultTagBatchAlertTheme]struct{}, len(themes))
	out := make([]ClosedResultTagBatchAlertTheme, 0, len(themes))
	for _, theme := range themes {
		if theme == "" {
			continue
		}
		if _, ok := seen[theme]; ok {
			continue
		}
		seen[theme] = struct{}{}
		out = append(out, theme)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func buildClosedResultTagBatchTrendWindowVersion(window ClosedResultTagBatchTrendWindow) string {
	type versionPayload struct {
		TotalProfiles         int                                 `json:"totalProfiles"`
		BaselineTotalUpdated  int                                 `json:"baselineTotalUpdated"`
		LatestTotalUpdated    int                                 `json:"latestTotalUpdated"`
		BaselineDominantCount int                                 `json:"baselineDominantCount"`
		LatestDominantCount   int                                 `json:"latestDominantCount"`
		Conclusion            ClosedResultTagBatchTrendConclusion `json:"conclusion"`
		AlertThemes           []ClosedResultTagBatchAlertTheme    `json:"alertThemes"`
		Points                []ClosedResultTagBatchTrendPoint    `json:"points"`
	}
	payload, _ := json.Marshal(versionPayload{
		TotalProfiles:         window.TotalProfiles,
		BaselineTotalUpdated:  window.BaselineTotalUpdated,
		LatestTotalUpdated:    window.LatestTotalUpdated,
		BaselineDominantCount: window.BaselineDominantCount,
		LatestDominantCount:   window.LatestDominantCount,
		Conclusion:            window.Conclusion,
		AlertThemes:           cloneClosedResultTagBatchAlertThemes(window.AlertThemes),
		Points:                cloneClosedResultTagBatchTrendPoints(window.Points),
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func buildClosedResultTagBatchTrendDigestListPollReportVersion(report ClosedResultTagBatchTrendDigestListPollReport) string {
	type snapshotPayload struct {
		Total                  int                                                `json:"total"`
		FirstVersion           string                                             `json:"firstVersion"`
		FirstRefreshConclusion ClosedResultTagBatchTrendRefreshConclusion         `json:"firstRefreshConclusion"`
		ByRefreshConclusion    map[ClosedResultTagBatchTrendRefreshConclusion]int `json:"byRefreshConclusion"`
	}
	type comparisonPayload struct {
		Changed                       bool                                                                `json:"changed"`
		Conclusion                    ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusion `json:"conclusion"`
		BeforeTotal                   int                                                                 `json:"beforeTotal"`
		AfterTotal                    int                                                                 `json:"afterTotal"`
		BeforeFirstVersion            string                                                              `json:"beforeFirstVersion"`
		AfterFirstVersion             string                                                              `json:"afterFirstVersion"`
		BeforeFirstRefreshConclusion  ClosedResultTagBatchTrendRefreshConclusion                          `json:"beforeFirstRefreshConclusion"`
		AfterFirstRefreshConclusion   ClosedResultTagBatchTrendRefreshConclusion                          `json:"afterFirstRefreshConclusion"`
		TotalChanged                  bool                                                                `json:"totalChanged"`
		FirstVersionChanged           bool                                                                `json:"firstVersionChanged"`
		FirstRefreshConclusionChanged bool                                                                `json:"firstRefreshConclusionChanged"`
		RefreshDistributionChanged    bool                                                                `json:"refreshDistributionChanged"`
		BeforeByRefreshConclusion     map[ClosedResultTagBatchTrendRefreshConclusion]int                  `json:"beforeByRefreshConclusion"`
		AfterByRefreshConclusion      map[ClosedResultTagBatchTrendRefreshConclusion]int                  `json:"afterByRefreshConclusion"`
	}
	type suggestionPayload struct {
		Changed                      bool                                                                `json:"changed"`
		RefreshSuggested             bool                                                                `json:"refreshSuggested"`
		Conclusion                   ClosedResultTagBatchTrendRefreshConclusion                          `json:"conclusion"`
		ComparisonConclusion         ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusion `json:"comparisonConclusion"`
		BeforeTotal                  int                                                                 `json:"beforeTotal"`
		AfterTotal                   int                                                                 `json:"afterTotal"`
		BeforeFirstVersion           string                                                              `json:"beforeFirstVersion"`
		AfterFirstVersion            string                                                              `json:"afterFirstVersion"`
		BeforeFirstRefreshConclusion ClosedResultTagBatchTrendRefreshConclusion                          `json:"beforeFirstRefreshConclusion"`
		AfterFirstRefreshConclusion  ClosedResultTagBatchTrendRefreshConclusion                          `json:"afterFirstRefreshConclusion"`
	}
	type versionPayload struct {
		Snapshot   snapshotPayload   `json:"snapshot"`
		Comparison comparisonPayload `json:"comparison"`
		Suggestion suggestionPayload `json:"suggestion"`
	}
	payload, _ := json.Marshal(versionPayload{
		Snapshot: snapshotPayload{
			Total:                  report.Snapshot.Total,
			FirstVersion:           report.Snapshot.FirstVersion,
			FirstRefreshConclusion: report.Snapshot.FirstRefreshConclusion,
			ByRefreshConclusion:    cloneClosedResultTagBatchTrendRefreshConclusionCounts(report.Snapshot.ByRefreshConclusion),
		},
		Comparison: comparisonPayload{
			Changed:                       report.Comparison.Changed,
			Conclusion:                    report.Comparison.Conclusion,
			BeforeTotal:                   report.Comparison.BeforeTotal,
			AfterTotal:                    report.Comparison.AfterTotal,
			BeforeFirstVersion:            report.Comparison.BeforeFirstVersion,
			AfterFirstVersion:             report.Comparison.AfterFirstVersion,
			BeforeFirstRefreshConclusion:  report.Comparison.BeforeFirstRefreshConclusion,
			AfterFirstRefreshConclusion:   report.Comparison.AfterFirstRefreshConclusion,
			TotalChanged:                  report.Comparison.TotalChanged,
			FirstVersionChanged:           report.Comparison.FirstVersionChanged,
			FirstRefreshConclusionChanged: report.Comparison.FirstRefreshConclusionChanged,
			RefreshDistributionChanged:    report.Comparison.RefreshDistributionChanged,
			BeforeByRefreshConclusion:     cloneClosedResultTagBatchTrendRefreshConclusionCounts(report.Comparison.BeforeByRefreshConclusion),
			AfterByRefreshConclusion:      cloneClosedResultTagBatchTrendRefreshConclusionCounts(report.Comparison.AfterByRefreshConclusion),
		},
		Suggestion: suggestionPayload{
			Changed:                      report.Suggestion.Changed,
			RefreshSuggested:             report.Suggestion.RefreshSuggested,
			Conclusion:                   report.Suggestion.Conclusion,
			ComparisonConclusion:         report.Suggestion.ComparisonConclusion,
			BeforeTotal:                  report.Suggestion.BeforeTotal,
			AfterTotal:                   report.Suggestion.AfterTotal,
			BeforeFirstVersion:           report.Suggestion.BeforeFirstVersion,
			AfterFirstVersion:            report.Suggestion.AfterFirstVersion,
			BeforeFirstRefreshConclusion: report.Suggestion.BeforeFirstRefreshConclusion,
			AfterFirstRefreshConclusion:  report.Suggestion.AfterFirstRefreshConclusion,
		},
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersion(report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport) string {
	type comparisonPayload struct {
		Changed        bool                                                                     `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                   `json:"beforeVersion"`
		AfterVersion   string                                                                   `json:"afterVersion"`
		VersionChanged bool                                                                     `json:"versionChanged"`
	}
	type suggestionPayload struct {
		Changed              bool                                                                     `json:"changed"`
		RefreshSuggested     bool                                                                     `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                               `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                   `json:"beforeVersion"`
		AfterVersion         string                                                                   `json:"afterVersion"`
	}
	type versionPayload struct {
		Comparison comparisonPayload `json:"comparison"`
		Suggestion suggestionPayload `json:"suggestion"`
	}
	payload, _ := json.Marshal(versionPayload{
		Comparison: comparisonPayload{
			Changed:        report.Comparison.Changed,
			Conclusion:     report.Comparison.Conclusion,
			BeforeVersion:  report.Comparison.BeforeVersion,
			AfterVersion:   report.Comparison.AfterVersion,
			VersionChanged: report.Comparison.VersionChanged,
		},
		Suggestion: suggestionPayload{
			Changed:              report.Suggestion.Changed,
			RefreshSuggested:     report.Suggestion.RefreshSuggested,
			Conclusion:           report.Suggestion.Conclusion,
			ComparisonConclusion: report.Suggestion.ComparisonConclusion,
			BeforeVersion:        report.Suggestion.BeforeVersion,
			AfterVersion:         report.Suggestion.AfterVersion,
		},
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersion(report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport) string {
	type comparisonPayload struct {
		Changed        bool                                                                                         `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                       `json:"beforeVersion"`
		AfterVersion   string                                                                                       `json:"afterVersion"`
		VersionChanged bool                                                                                         `json:"versionChanged"`
	}
	type suggestionPayload struct {
		Changed              bool                                                                                         `json:"changed"`
		RefreshSuggested     bool                                                                                         `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                   `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                                       `json:"beforeVersion"`
		AfterVersion         string                                                                                       `json:"afterVersion"`
	}
	type versionPayload struct {
		Comparison comparisonPayload `json:"comparison"`
		Suggestion suggestionPayload `json:"suggestion"`
	}
	payload, _ := json.Marshal(versionPayload{
		Comparison: comparisonPayload{
			Changed:        report.Comparison.Changed,
			Conclusion:     report.Comparison.Conclusion,
			BeforeVersion:  report.Comparison.BeforeVersion,
			AfterVersion:   report.Comparison.AfterVersion,
			VersionChanged: report.Comparison.VersionChanged,
		},
		Suggestion: suggestionPayload{
			Changed:              report.Suggestion.Changed,
			RefreshSuggested:     report.Suggestion.RefreshSuggested,
			Conclusion:           report.Suggestion.Conclusion,
			ComparisonConclusion: report.Suggestion.ComparisonConclusion,
			BeforeVersion:        report.Suggestion.BeforeVersion,
			AfterVersion:         report.Suggestion.AfterVersion,
		},
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) string {
	type comparisonPayload struct {
		Changed        bool                                                                                                             `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                                           `json:"beforeVersion"`
		AfterVersion   string                                                                                                           `json:"afterVersion"`
		VersionChanged bool                                                                                                             `json:"versionChanged"`
	}
	type suggestionPayload struct {
		Changed              bool                                                                                                             `json:"changed"`
		RefreshSuggested     bool                                                                                                             `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                       `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                                                           `json:"beforeVersion"`
		AfterVersion         string                                                                                                           `json:"afterVersion"`
	}
	type versionPayload struct {
		Comparison comparisonPayload `json:"comparison"`
		Suggestion suggestionPayload `json:"suggestion"`
	}
	payload, _ := json.Marshal(versionPayload{
		Comparison: comparisonPayload{
			Changed:        report.Comparison.Changed,
			Conclusion:     report.Comparison.Conclusion,
			BeforeVersion:  report.Comparison.BeforeVersion,
			AfterVersion:   report.Comparison.AfterVersion,
			VersionChanged: report.Comparison.VersionChanged,
		},
		Suggestion: suggestionPayload{
			Changed:              report.Suggestion.Changed,
			RefreshSuggested:     report.Suggestion.RefreshSuggested,
			Conclusion:           report.Suggestion.Conclusion,
			ComparisonConclusion: report.Suggestion.ComparisonConclusion,
			BeforeVersion:        report.Suggestion.BeforeVersion,
			AfterVersion:         report.Suggestion.AfterVersion,
		},
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) string {
	type comparisonPayload struct {
		Changed        bool                                                                                                                                 `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                                                               `json:"beforeVersion"`
		AfterVersion   string                                                                                                                               `json:"afterVersion"`
		VersionChanged bool                                                                                                                                 `json:"versionChanged"`
	}
	type suggestionPayload struct {
		Changed              bool                                                                                                                                 `json:"changed"`
		RefreshSuggested     bool                                                                                                                                 `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                           `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                                                                               `json:"beforeVersion"`
		AfterVersion         string                                                                                                                               `json:"afterVersion"`
	}
	type versionPayload struct {
		Comparison comparisonPayload `json:"comparison"`
		Suggestion suggestionPayload `json:"suggestion"`
	}
	payload, _ := json.Marshal(versionPayload{
		Comparison: comparisonPayload{
			Changed:        report.Comparison.Changed,
			Conclusion:     report.Comparison.Conclusion,
			BeforeVersion:  report.Comparison.BeforeVersion,
			AfterVersion:   report.Comparison.AfterVersion,
			VersionChanged: report.Comparison.VersionChanged,
		},
		Suggestion: suggestionPayload{
			Changed:              report.Suggestion.Changed,
			RefreshSuggested:     report.Suggestion.RefreshSuggested,
			Conclusion:           report.Suggestion.Conclusion,
			ComparisonConclusion: report.Suggestion.ComparisonConclusion,
			BeforeVersion:        report.Suggestion.BeforeVersion,
			AfterVersion:         report.Suggestion.AfterVersion,
		},
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) string {
	type comparisonPayload struct {
		Changed        bool                                                                                                                                                     `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                                                                                   `json:"beforeVersion"`
		AfterVersion   string                                                                                                                                                   `json:"afterVersion"`
		VersionChanged bool                                                                                                                                                     `json:"versionChanged"`
	}
	type suggestionPayload struct {
		Changed              bool                                                                                                                                                     `json:"changed"`
		RefreshSuggested     bool                                                                                                                                                     `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                                               `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                                                                                                   `json:"beforeVersion"`
		AfterVersion         string                                                                                                                                                   `json:"afterVersion"`
	}
	type versionPayload struct {
		Comparison comparisonPayload `json:"comparison"`
		Suggestion suggestionPayload `json:"suggestion"`
	}
	payload, _ := json.Marshal(versionPayload{
		Comparison: comparisonPayload{
			Changed:        report.Comparison.Changed,
			Conclusion:     report.Comparison.Conclusion,
			BeforeVersion:  report.Comparison.BeforeVersion,
			AfterVersion:   report.Comparison.AfterVersion,
			VersionChanged: report.Comparison.VersionChanged,
		},
		Suggestion: suggestionPayload{
			Changed:              report.Suggestion.Changed,
			RefreshSuggested:     report.Suggestion.RefreshSuggested,
			Conclusion:           report.Suggestion.Conclusion,
			ComparisonConclusion: report.Suggestion.ComparisonConclusion,
			BeforeVersion:        report.Suggestion.BeforeVersion,
			AfterVersion:         report.Suggestion.AfterVersion,
		},
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) string {
	type comparisonPayload struct {
		Changed        bool                                                                                                                                                                         `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                                                                                                       `json:"beforeVersion"`
		AfterVersion   string                                                                                                                                                                       `json:"afterVersion"`
		VersionChanged bool                                                                                                                                                                         `json:"versionChanged"`
	}
	type suggestionPayload struct {
		Changed              bool                                                                                                                                                                         `json:"changed"`
		RefreshSuggested     bool                                                                                                                                                                         `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                                                                   `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                                                                                                                       `json:"beforeVersion"`
		AfterVersion         string                                                                                                                                                                       `json:"afterVersion"`
	}
	payload, _ := json.Marshal(struct {
		Comparison comparisonPayload `json:"comparison"`
		Suggestion suggestionPayload `json:"suggestion"`
	}{
		Comparison: comparisonPayload{
			Changed:        report.Comparison.Changed,
			Conclusion:     report.Comparison.Conclusion,
			BeforeVersion:  report.Comparison.BeforeVersion,
			AfterVersion:   report.Comparison.AfterVersion,
			VersionChanged: report.Comparison.VersionChanged,
		},
		Suggestion: suggestionPayload{
			Changed:              report.Suggestion.Changed,
			RefreshSuggested:     report.Suggestion.RefreshSuggested,
			Conclusion:           report.Suggestion.Conclusion,
			ComparisonConclusion: report.Suggestion.ComparisonConclusion,
			BeforeVersion:        report.Suggestion.BeforeVersion,
			AfterVersion:         report.Suggestion.AfterVersion,
		},
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) string {
	type comparisonPayload struct {
		Changed        bool                                                                                                                                                                                             `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                                                                                                                           `json:"beforeVersion"`
		AfterVersion   string                                                                                                                                                                                           `json:"afterVersion"`
		VersionChanged bool                                                                                                                                                                                             `json:"versionChanged"`
	}
	type suggestionPayload struct {
		Changed              bool                                                                                                                                                                                             `json:"changed"`
		RefreshSuggested     bool                                                                                                                                                                                             `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                                                                                       `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                                                                                                                                           `json:"beforeVersion"`
		AfterVersion         string                                                                                                                                                                                           `json:"afterVersion"`
	}
	payload, _ := json.Marshal(struct {
		Comparison comparisonPayload `json:"comparison"`
		Suggestion suggestionPayload `json:"suggestion"`
	}{
		Comparison: comparisonPayload{
			Changed:        report.Comparison.Changed,
			Conclusion:     report.Comparison.Conclusion,
			BeforeVersion:  report.Comparison.BeforeVersion,
			AfterVersion:   report.Comparison.AfterVersion,
			VersionChanged: report.Comparison.VersionChanged,
		},
		Suggestion: suggestionPayload{
			Changed:              report.Suggestion.Changed,
			RefreshSuggested:     report.Suggestion.RefreshSuggested,
			Conclusion:           report.Suggestion.Conclusion,
			ComparisonConclusion: report.Suggestion.ComparisonConclusion,
			BeforeVersion:        report.Suggestion.BeforeVersion,
			AfterVersion:         report.Suggestion.AfterVersion,
		},
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) string {
	type comparisonPayload struct {
		Changed        bool                                                                                                                                                                                                                                     `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                                                                                                                                                                   `json:"beforeVersion"`
		AfterVersion   string                                                                                                                                                                                                                                   `json:"afterVersion"`
		VersionChanged bool                                                                                                                                                                                                                                     `json:"versionChanged"`
	}
	type suggestionPayload struct {
		Changed              bool                                                                                                                                                                                                                                     `json:"changed"`
		RefreshSuggested     bool                                                                                                                                                                                                                                     `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                                                                                                                               `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                                                                                                                                                                                   `json:"beforeVersion"`
		AfterVersion         string                                                                                                                                                                                                                                   `json:"afterVersion"`
	}
	payload, _ := json.Marshal(struct {
		Comparison comparisonPayload `json:"comparison"`
		Suggestion suggestionPayload `json:"suggestion"`
	}{
		Comparison: comparisonPayload{
			Changed:        report.Comparison.Changed,
			Conclusion:     report.Comparison.Conclusion,
			BeforeVersion:  report.Comparison.BeforeVersion,
			AfterVersion:   report.Comparison.AfterVersion,
			VersionChanged: report.Comparison.VersionChanged,
		},
		Suggestion: suggestionPayload{
			Changed:              report.Suggestion.Changed,
			RefreshSuggested:     report.Suggestion.RefreshSuggested,
			Conclusion:           report.Suggestion.Conclusion,
			ComparisonConclusion: report.Suggestion.ComparisonConclusion,
			BeforeVersion:        report.Suggestion.BeforeVersion,
			AfterVersion:         report.Suggestion.AfterVersion,
		},
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func buildClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersion(report ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport) string {
	type comparisonPayload struct {
		Changed        bool                                                                                                                                                                                                                 `json:"changed"`
		Conclusion     ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"conclusion"`
		BeforeVersion  string                                                                                                                                                                                                               `json:"beforeVersion"`
		AfterVersion   string                                                                                                                                                                                                               `json:"afterVersion"`
		VersionChanged bool                                                                                                                                                                                                                 `json:"versionChanged"`
	}
	type suggestionPayload struct {
		Changed              bool                                                                                                                                                                                                                 `json:"changed"`
		RefreshSuggested     bool                                                                                                                                                                                                                 `json:"refreshSuggested"`
		Conclusion           ClosedResultTagBatchTrendRefreshConclusion                                                                                                                                                                           `json:"conclusion"`
		ComparisonConclusion ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusion `json:"comparisonConclusion"`
		BeforeVersion        string                                                                                                                                                                                                               `json:"beforeVersion"`
		AfterVersion         string                                                                                                                                                                                                               `json:"afterVersion"`
	}
	payload, _ := json.Marshal(struct {
		Comparison comparisonPayload `json:"comparison"`
		Suggestion suggestionPayload `json:"suggestion"`
	}{
		Comparison: comparisonPayload{
			Changed:        report.Comparison.Changed,
			Conclusion:     report.Comparison.Conclusion,
			BeforeVersion:  report.Comparison.BeforeVersion,
			AfterVersion:   report.Comparison.AfterVersion,
			VersionChanged: report.Comparison.VersionChanged,
		},
		Suggestion: suggestionPayload{
			Changed:              report.Suggestion.Changed,
			RefreshSuggested:     report.Suggestion.RefreshSuggested,
			Conclusion:           report.Suggestion.Conclusion,
			ComparisonConclusion: report.Suggestion.ComparisonConclusion,
			BeforeVersion:        report.Suggestion.BeforeVersion,
			AfterVersion:         report.Suggestion.AfterVersion,
		},
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func differenceClosedResultTagBatchAlertThemes(left, right []ClosedResultTagBatchAlertTheme) []ClosedResultTagBatchAlertTheme {
	if len(left) == 0 {
		return nil
	}
	blocked := make(map[ClosedResultTagBatchAlertTheme]struct{}, len(right))
	for _, theme := range right {
		blocked[theme] = struct{}{}
	}
	out := make([]ClosedResultTagBatchAlertTheme, 0, len(left))
	for _, theme := range left {
		if theme == "" {
			continue
		}
		if _, ok := blocked[theme]; ok {
			continue
		}
		out = append(out, theme)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func closedResultTagBatchTrendConclusion(window ClosedResultTagBatchTrendWindow) ClosedResultTagBatchTrendConclusion {
	switch {
	case window.LatestTotalUpdated > window.BaselineTotalUpdated:
		return ClosedResultTagBatchTrendConclusionUpgraded
	case window.LatestTotalUpdated < window.BaselineTotalUpdated:
		return ClosedResultTagBatchTrendConclusionDowngraded
	case window.LatestDominantCount > window.BaselineDominantCount:
		return ClosedResultTagBatchTrendConclusionUpgraded
	case window.LatestDominantCount < window.BaselineDominantCount:
		return ClosedResultTagBatchTrendConclusionDowngraded
	default:
		return ClosedResultTagBatchTrendConclusionUnchanged
	}
}

func closedResultAuditTagBatchPresetTags(preset ClosedResultAuditTagBatchPreset) ([]string, bool) {
	switch preset {
	case ClosedResultAuditTagBatchPresetManualReview:
		return []string{string(ClosedResultAuditTagBatchPresetManualReview)}, true
	case ClosedResultAuditTagBatchPresetNeedsCompensation:
		return []string{string(ClosedResultAuditTagBatchPresetNeedsCompensation)}, true
	case ClosedResultAuditTagBatchPresetTaxed:
		return []string{string(ClosedResultAuditTagBatchPresetTaxed)}, true
	default:
		return nil, false
	}
}

func (r *Runtime) mutateClosedResultAuditTags(query ClosedResultDashboardQuery, tags []string, add bool) (ClosedResultTagBatchMutationSummary, error) {
	normalized := normalizeClosedResultAuditTags(tags)
	summary := ClosedResultTagBatchMutationSummary{
		GeneratedAt: time.Now(),
	}
	if add {
		summary.AddedTags = cloneClosedResultAuditTagList(normalized)
	} else {
		summary.RemovedTags = cloneClosedResultAuditTagList(normalized)
	}
	if len(normalized) == 0 {
		return summary, nil
	}

	tradeWindow, err := r.QueryTradeArchives(query.Trade)
	if err != nil {
		return ClosedResultTagBatchMutationSummary{}, err
	}
	for _, record := range tradeWindow.Items {
		updatedTags := mutateClosedResultAuditTagList(record.AuditTags, normalized, add)
		if closedResultAuditTagsEqual(record.AuditTags, updatedTags) {
			continue
		}
		record.AuditTags = updatedTags
		if err := r.persistTradeArchive(record); err != nil {
			return ClosedResultTagBatchMutationSummary{}, err
		}
		summary.TradeUpdated++
		summary.TradeSessionIDs = append(summary.TradeSessionIDs, record.SessionID)
	}

	auctionWindow, err := r.QueryClosedAuctionListings(query.Auction)
	if err != nil {
		return ClosedResultTagBatchMutationSummary{}, err
	}
	for _, listing := range auctionWindow.Items {
		updatedTags := mutateClosedResultAuditTagList(listing.AuditTags, normalized, add)
		if closedResultAuditTagsEqual(listing.AuditTags, updatedTags) {
			continue
		}
		listing.AuditTags = updatedTags
		if err := r.persistClosedAuctionListing(listing); err != nil {
			return ClosedResultTagBatchMutationSummary{}, err
		}
		summary.AuctionUpdated++
		summary.AuctionListingIDs = append(summary.AuctionListingIDs, listing.ID)
	}
	summary.TotalUpdated = summary.TradeUpdated + summary.AuctionUpdated
	return summary, nil
}

func normalizeClosedResultAuditTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func mutateClosedResultAuditTagList(current, tags []string, add bool) []string {
	base := normalizeClosedResultAuditTags(current)
	target := normalizeClosedResultAuditTags(tags)
	if len(target) == 0 {
		return cloneClosedResultAuditTagList(base)
	}
	if add {
		merged := append(cloneClosedResultAuditTagList(base), target...)
		return normalizeClosedResultAuditTags(merged)
	}
	removeSet := make(map[string]struct{}, len(target))
	for _, tag := range target {
		removeSet[tag] = struct{}{}
	}
	out := make([]string, 0, len(base))
	for _, tag := range base {
		if _, ok := removeSet[tag]; ok {
			continue
		}
		out = append(out, tag)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func closedResultAuditTagsEqual(left, right []string) bool {
	left = normalizeClosedResultAuditTags(left)
	right = normalizeClosedResultAuditTags(right)
	if len(left) != len(right) {
		return false
	}
	for idx := range left {
		if left[idx] != right[idx] {
			return false
		}
	}
	return true
}

func mergeClosedResultAuditTagCounts(tradeCounts, auctionCounts map[string]int) map[string]int {
	if len(tradeCounts) == 0 && len(auctionCounts) == 0 {
		return map[string]int{}
	}
	merged := make(map[string]int, len(tradeCounts)+len(auctionCounts))
	for tag, count := range tradeCounts {
		merged[tag] += count
	}
	for tag, count := range auctionCounts {
		merged[tag] += count
	}
	return merged
}

func (r *Runtime) persistTradeArchive(record trade.ArchiveRecord) error {
	repo := r.TradeArchiveRepository()
	if repo == nil {
		return nil
	}
	if err := repo.SaveTradeArchive(record); err != nil {
		return joinErrors(err, r.recordTradeArchiveCompensationTask(record, err))
	}
	return nil
}

func (r *Runtime) persistClosedAuctionListing(listing auction.Listing) error {
	repo := r.ClosedAuctionListingRepository()
	if repo == nil {
		return nil
	}
	if err := repo.SaveClosedListing(listing); err != nil {
		return joinErrors(err, r.recordClosedAuctionListingCompensationTask(listing, err))
	}
	return nil
}
