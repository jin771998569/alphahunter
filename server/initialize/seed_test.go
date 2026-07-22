package initialize

import (
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/global"
	"alphahunter/model"
)

// init wires a no-op logger so seed.go's global.AH_LOG calls
// don't nil-deref. We use init() instead of TestMain so we don't
// collide with the TestMain in gorm_test.go (same package).
// Both gorm_test and seed_test see the no-op logger before any
// test runs.
//
// Re-assign unconditionally so that if another init or test
// file clobbered it, we still have a valid logger for our tests.
func init() {
	global.AH_LOG = zap.NewNop()
}

// setupSeedTestDB builds a fresh in-memory SQLite with the
// scheduler_jobs table migrated. Each test gets its own DSN
// so rows don't leak between cases.
func setupSeedTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:seed_test_" + t.Name() + "?mode=memory&cache=private"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.SchedulerJob{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

// TestPromoteCronSpec — table-driven, covers the two spec
// shapes yaml can carry + the edge cases.
//
// Definition of "field count": number of whitespace-separated
// tokens. 5 fields = 4 spaces, 6 fields = 5 spaces. The function
// uses strings.Count(" ") as the gate (>= 5 means "already 6
// fields, leave alone"; < 5 means "5 fields, prepend '0 '").
func TestPromoteCronSpec(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("load tz: %v", err)
	}
	cases := []struct {
		in, want string
		remark   string
	}{
		// 5-field (4 spaces) -> prepend "0 "
		{"0 9 * * 1-5", "0 0 9 * * 1-5", "5-field 'min hour dom mon dow'"},
		{"30 16 * * *", "0 30 16 * * *", "5-field 'min hour dom mon dow' 30min"},
		// 6-field (5 spaces) -> leave alone
		{"0 0 9 * * 1-5", "0 0 9 * * 1-5", "6-field already, sec=0"},
		{"30 0 9 * * 1-5", "30 0 9 * * 1-5", "6-field already, sec=30"},
		{"* * 9-15 * * 1-5", "0 * 9-15 * * 1-5", "legacy quote_sync every-second spec"},
		// whitespace-tolerant
		{"  0 0 9 * * 1-5  ", "0 0 9 * * 1-5", "trimmed 6-field"},
		// empty
		{"", "", "empty -> empty"},
	}
	for _, c := range cases {
		got := PromoteCronSpec(c.in, loc)
		if got != c.want {
			t.Errorf("PromoteCronSpec(%q) = %q, want %q (%s)",
				c.in, got, c.want, c.remark)
		}
	}
}

func TestPromoteCronSpec_NormalizesLegacyQuoteEverySecond(t *testing.T) {
	got := PromoteCronSpec("* * 9-15 * * 1-5", time.UTC)
	if got != "0 * 9-15 * * 1-5" {
		t.Fatalf("got %q, want minute cadence", got)
	}
}

// TestSeedSchedulerJobsIfEmpty_EmptyDBSeedsAll — case 1 from
// the spec: empty DB + 3 yaml jobs → after seed, DB has 3 rows
// (with 5→6-field promotion applied).
func TestSeedSchedulerJobsIfEmpty_EmptyDBSeedsAll(t *testing.T) {
	db := setupSeedTestDB(t)
	loc := time.UTC

	yaml := []config.SchedulerJob{
		{Name: "stock_list_sync", Spec: "0 0 0 * * 0", Enabled: true},
		{Name: "kline_sync", Spec: "0 30 16 * * *", Enabled: true},
		{Name: "quote_sync", Spec: "* * 9-15 * * 1-5", Enabled: true},
	}

	if err := seedSchedulerJobs(db, yaml, loc); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var rows []model.SchedulerJob
	if err := db.Order("name asc").Find(&rows).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}

	// The exact legacy quote_sync value is normalized from every
	// second to second=0; other six-field specs pass through.
	want := map[string]string{
		"stock_list_sync": "0 0 0 * * 0",
		"kline_sync":      "0 30 16 * * *",
		"quote_sync":      "0 * 9-15 * * 1-5",
	}
	for _, r := range rows {
		w, ok := want[r.Name]
		if !ok {
			t.Errorf("unexpected row: %q", r.Name)
			continue
		}
		if r.Spec != w {
			t.Errorf("%s spec = %q, want %q", r.Name, r.Spec, w)
		}
		// Description should be tagged as seeded.
		if r.Description == "" {
			t.Errorf("%s description empty (should be seeded)", r.Name)
		}
	}
}

func TestSeedSchedulerJobsIfEmpty_NormalizesPersistedLegacyQuoteSpec(t *testing.T) {
	db := setupSeedTestDB(t)
	if err := db.Create(&model.SchedulerJob{
		Name:    "quote_sync",
		Spec:    "* * 9-15 * * 1-5",
		Enabled: true,
	}).Error; err != nil {
		t.Fatalf("seed legacy row: %v", err)
	}

	if err := seedSchedulerJobs(db, nil, time.UTC); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var row model.SchedulerJob
	if err := db.Where("name = ?", "quote_sync").First(&row).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if row.Spec != "0 * 9-15 * * 1-5" {
		t.Fatalf("spec=%q, want persisted minute cadence", row.Spec)
	}
}

func TestSeedSchedulerJobs_MigratesLegacyFinancialSpecs(t *testing.T) {
	for _, legacy := range []string{
		"0 0 1 1,4,7,10 *",
		"0 0 0 1 1,4,7,10 *",
	} {
		t.Run(legacy, func(t *testing.T) {
			db := setupSeedTestDB(t)
			if err := db.Create(&model.SchedulerJob{
				Name:    "financial_sync",
				Spec:    legacy,
				Enabled: true,
			}).Error; err != nil {
				t.Fatalf("seed legacy row: %v", err)
			}

			if err := seedSchedulerJobs(db, nil, time.UTC); err != nil {
				t.Fatalf("seed: %v", err)
			}

			var row model.SchedulerJob
			if err := db.Where("name = ?", "financial_sync").First(&row).Error; err != nil {
				t.Fatalf("query: %v", err)
			}
			if row.Spec != "0 0 1 * 1-4,7-8,10 *" {
				t.Fatalf("spec = %q", row.Spec)
			}
		})
	}
}

func TestSeedSchedulerJobs_PreservesCustomFinancialSpec(t *testing.T) {
	db := setupSeedTestDB(t)
	if err := db.Create(&model.SchedulerJob{
		Name:    "financial_sync",
		Spec:    "0 30 2 * * 1",
		Enabled: true,
	}).Error; err != nil {
		t.Fatalf("seed custom row: %v", err)
	}

	if err := seedSchedulerJobs(db, nil, time.UTC); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var row model.SchedulerJob
	if err := db.Where("name = ?", "financial_sync").First(&row).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if row.Spec != "0 30 2 * * 1" {
		t.Fatalf("custom spec overwritten: %q", row.Spec)
	}
}

// TestSeedSchedulerJobs_NonEmptyDBUpserts — case 2: DB
// already has rows → seed inserts any new yaml entries
// (ON CONFLICT DO NOTHING) while preserving user-edited
// rows. The pre-existing user_edited row must survive
// unchanged; the 2 new yaml jobs (stock_list_sync +
// kline_sync) must be inserted. Total 3 rows.
//
// G18.8 fix: previous version had `if count > 0 { return
// nil }` which meant new yaml entries were never added
// on existing DBs. This test guards against regression
// — adding a new job to config.yaml must auto-seed it on
// next boot.
func TestSeedSchedulerJobs_NonEmptyDBUpserts(t *testing.T) {
	db := setupSeedTestDB(t)
	loc := time.UTC

	// Pre-seed one row.
	if err := db.Create(&model.SchedulerJob{
		Name:    "user_edited",
		Spec:    "0 0 12 * * 1-5",
		Enabled: true,
	}).Error; err != nil {
		t.Fatalf("pre-seed: %v", err)
	}

	yaml := []config.SchedulerJob{
		{Name: "stock_list_sync", Spec: "0 0 0 * * 0", Enabled: true},
		{Name: "kline_sync", Spec: "0 30 16 * * *", Enabled: true},
	}

	if err := seedSchedulerJobs(db, yaml, loc); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var rows []model.SchedulerJob
	if err := db.Find(&rows).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(rows) != 3 {
		// user_edited + stock_list_sync + kline_sync
		t.Fatalf("expected 3 rows (user_edited preserved + 2 new yaml), got %d", len(rows))
	}

	// user_edited must survive with its custom spec unchanged.
	var ue model.SchedulerJob
	if err := db.Where("name = ?", "user_edited").First(&ue).Error; err != nil {
		t.Fatalf("query user_edited: %v", err)
	}
	if ue.Spec != "0 0 12 * * 1-5" {
		t.Errorf("user_edited spec was overwritten: got %q, want 0 0 12 * * 1-5", ue.Spec)
	}

	// New yaml jobs must be inserted with the yaml-enabled flag.
	var sls model.SchedulerJob
	if err := db.Where("name = ?", "stock_list_sync").First(&sls).Error; err != nil {
		t.Fatalf("query stock_list_sync: %v", err)
	}
	if !sls.Enabled {
		t.Errorf("stock_list_sync should be enabled per yaml")
	}
	if !strings.HasPrefix(sls.Description, "[seeded from yaml]") {
		t.Errorf("expected seeded-from-yaml description, got %q", sls.Description)
	}
}

// TestSeedSchedulerJobsIfEmpty_PromotesFiveField — case 3: a
// genuine 5-field spec in yaml (4 spaces) → after seed, the DB
// row is 6-field (with "0 " prepended). This is the regression
// test for the case where a user writes a 5-field spec in yaml
// like "0 9 * * 1-5" (every weekday at 9am) and the seed path
// must promote it to "0 0 9 * * 1-5" before saving.
func TestSeedSchedulerJobsIfEmpty_PromotesFiveField(t *testing.T) {
	db := setupSeedTestDB(t)
	loc := time.UTC

	yaml := []config.SchedulerJob{
		{Name: "weekday_morning", Spec: "0 9 * * 1-5", Enabled: true},
	}
	if err := seedSchedulerJobs(db, yaml, loc); err != nil {
		t.Fatalf("seed: %v", err)
	}
	var row model.SchedulerJob
	if err := db.Where("name = ?", "weekday_morning").First(&row).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	want := "0 0 9 * * 1-5"
	if row.Spec != want {
		t.Errorf("spec = %q, want %q (5-field must be promoted)", row.Spec, want)
	}
}

// TestSeedSchedulerJobsIfEmpty_NilDB — the function must be a
// no-op when db is nil (defensive — init code passes db
// unconditionally, but tests may construct without).
func TestSeedSchedulerJobsIfEmpty_NilDB(t *testing.T) {
	if err := seedSchedulerJobs(nil, []config.SchedulerJob{
		{Name: "x", Spec: "0 0 * * * *", Enabled: true},
	}, time.UTC); err != nil {
		t.Errorf("expected nil err on nil db, got %v", err)
	}
}
