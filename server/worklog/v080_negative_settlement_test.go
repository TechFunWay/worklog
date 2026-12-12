package worklog

import (
	"path/filepath"
	"testing"

	"gorm.io/gorm"
	"smallgo/server/database"
)

// newSettleTestDB 起独立临时库并建表，返回库与一个老板用户 ID。
// 直接复用框架的 InitDB/AutoMigrate，保证跑的是生产同一套 schema。
func newSettleTestDB(t *testing.T) (*gorm.DB, uint) {
	t.Helper()
	db, err := database.InitDB(filepath.Join(t.TempDir(), "settle.db"))
	if err != nil {
		t.Fatalf("初始化测试库失败：%v", err)
	}
	if err := database.AutoMigrate(db); err != nil {
		t.Fatalf("建表失败：%v", err)
	}
	user := database.User{Username: "settle-boss", Password: "x", Role: "admin", Status: 1, AuthVersion: 1, APIKey: "k"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("建用户失败：%v", err)
	}
	return db, user.ID
}

// TestSettleAdvanceOverWorkNeverWritesNegativePayment 锁死 2026-12-12 七维复查发现的高危缺陷：
// 借支多于记工（应付为负）时结算不能写负数付款流水，否则工资条显示「已付 ¥-500.00」。
func TestSettleAdvanceOverWorkNeverWritesNegativePayment(t *testing.T) {
	db, uid := newSettleTestDB(t)

	worker := Worker{UserID: uid, Name: "倒挂工人", WorkerNo: "N1", DailyWageCents: 30000}
	if err := db.Create(&worker).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&Advance{
		UserID: uid, WorkerID: worker.ID, Date: "2047-03-05", AmountCents: 50000,
		Method: "cash", Note: "借支",
	}).Error; err != nil {
		t.Fatal(err)
	}

	s, err := doSettle(db, uid, worker.ID, settleInput{
		Start: "2047-03-01", End: "2047-03-31", Note: "倒挂",
	})
	if err != nil {
		t.Fatalf("结算失败：%v", err)
	}
	if s.PayableCents >= 0 {
		t.Fatalf("预期应付为负，实际 %d", s.PayableCents)
	}
	if s.PaidCents != 0 {
		t.Fatalf("负应付的结算单已付必须为 0，实际 %d", s.PaidCents)
	}

	var payments []SettlementPayment
	if err := db.Where("settlement_id = ?", s.ID).Find(&payments).Error; err != nil {
		t.Fatal(err)
	}
	if len(payments) != 0 {
		t.Fatalf("负应付不应产生付款流水，实际 %d 条：%+v", len(payments), payments)
	}

	// 列表展示也不能把负数已付回填出来
	fillSettlementDerived(s, 0)
	if s.PaidCents < 0 || s.DueCents < 0 {
		t.Fatalf("派生字段出现负数：paid=%d due=%d", s.PaidCents, s.DueCents)
	}
}

// TestFixNegativeSettlementPaymentsMigration 覆盖 0.8.0 的数据修复迁移：
// 历史负数流水归零留痕、对应结算单已付归零、应付保持负数、重复执行幂等。
func TestFixNegativeSettlementPaymentsMigration(t *testing.T) {
	db, uid := newSettleTestDB(t)

	worker := Worker{UserID: uid, Name: "历史脏数据", WorkerNo: "N2", DailyWageCents: 30000}
	if err := db.Create(&worker).Error; err != nil {
		t.Fatal(err)
	}
	st := Settlement{
		UserID: uid, WorkerID: worker.ID, PeriodStart: "2047-01-01", PeriodEnd: "2047-01-31",
		WorkAmountCents: 0, AdvanceAmountCents: 8000, PayableCents: -8000, PaidCents: -8000,
		PayStatus: PayStatusPaid, Note: "结借支",
	}
	if err := db.Create(&st).Error; err != nil {
		t.Fatal(err)
	}
	pay := SettlementPayment{
		UserID: uid, SettlementID: st.ID, WorkerID: worker.ID, AmountCents: -8000,
		Method: "cash", PaidOn: "2026-12-01", Note: "结算时支付",
	}
	if err := db.Create(&pay).Error; err != nil {
		t.Fatal(err)
	}

	if err := fixNegativeSettlementPayments(db); err != nil {
		t.Fatalf("迁移失败：%v", err)
	}

	var got SettlementPayment
	if err := db.First(&got, pay.ID).Error; err != nil {
		t.Fatalf("流水应保留（归零留痕），实际查询失败：%v", err)
	}
	if got.AmountCents != 0 {
		t.Fatalf("负数流水应归零，实际 %d", got.AmountCents)
	}

	var gotSt Settlement
	if err := db.First(&gotSt, st.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotSt.PaidCents != 0 {
		t.Fatalf("结算单负数已付应归零，实际 %d", gotSt.PaidCents)
	}
	if gotSt.PayableCents != -8000 {
		t.Fatalf("应付不应被迁移改动，实际 %d", gotSt.PayableCents)
	}

	if err := fixNegativeSettlementPayments(db); err != nil {
		t.Fatalf("迁移重复执行失败：%v", err)
	}
}
