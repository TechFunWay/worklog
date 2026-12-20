// migration.go — v0.6.0 三项粉丝需求（记工补贴、借支选工地、结算分期实付）的数据回填。
//
// 结构（加列/加表）由 AutoMigrate 负责；这里只做「老数据补值」，全部幂等：
// 每条 UPDATE 都带一个跑过就不会再命中的哨兵条件，重复执行无副作用。
package worklog

import (
	"gorm.io/gorm"
	"smallgo/server/database"
	"smallgo/server/user"
)

// 注意：Version 必须 ≤ 运行中二进制的 version.Version，否则 RunUpgrades 会跳过本脚本。
// 发版时 VERSION 同步改成 0.6.0（三处：VERSION / app.json / fnpack/manifest）。
// 万一脚本没跑，fillSettlementDerived 与工资条展示也有兜底，不会把历史工资条
// 显示成「全额欠薪」，但 wage_cents 会缺值（明细里工钱列显示 0），仍需正常升级。
func init() {
	database.Upgrades = append(database.Upgrades, database.Upgrade{
		Version: "0.6.0",
		Name:    "worklog_subsidy_advance_project_settlement_paid",
		Upgrade: func(db *gorm.DB) error {
			return backfillV06(db)
		},
	})
	// v0.7.2 补跑：0.6.0 的哨兵条件写的是 wage_cents = 0 / paid_cents = 0，
	// 而 GORM AutoMigrate 给老表加列时填的是 NULL，SQL 里 NULL = 0 为假，
	// 于是老库升级后这两处一行都没回填（2026-11-28 界面测试实测：61 条记工的
	// 工钱、2 张结算单的已付全是 NULL，导出 CSV 的「工钱(元)」整列为 0.00、
	// 考勤 Excel 的「已付(元)」为 0）。0.6.0 的条件已改成兼容 NULL，
	// 这里再补一版，让已经记过 0.6.0 升级记录的库也能修好。
	database.Upgrades = append(database.Upgrades, database.Upgrade{
		Version: "0.7.2",
		Name:    "worklog_backfill_v06_null_sentinel_fix",
		Upgrade: func(db *gorm.DB) error {
			return backfillV06(db)
		},
	})
	// v0.7.4 修复：旧回填曾把 wage_cents = 0 也当哨兵，可能把「0 工钱 + 补贴」
	// 记录改成 wage_cents = amount_cents。已经应用过旧脚本的库不会再跑 0.7.2，
	// 因此这里按金额不变式主动校正不一致行；一致行不会命中，重复执行安全。
	database.Upgrades = append(database.Upgrades, database.Upgrade{
		Version: "0.7.4",
		Name:    "worklog_repair_wage_invariant",
		Upgrade: func(db *gorm.DB) error {
			return repairWageInvariant(db)
		},
	})
	// v0.7.8 工时统计：补齐规则默认值，并对新类型加“同工人同日期同工地唯一”约束。
	// 新类型此前不存在，不会命中历史数据；旧 hour2day 与其它记工不受影响。
	database.Upgrades = append(database.Upgrades, database.Upgrade{
		Version: "0.7.8",
		Name:    "worklog_hour2day_split_rule",
		Upgrade: func(db *gorm.DB) error {
			if err := db.Exec("UPDATE shift_rules SET rounding_mode = ? WHERE rounding_mode IS NULL OR rounding_mode = ?", RoundCeil, "").Error; err != nil {
				return err
			}
			return db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_work_records_hour2day_split_unique ON work_records(user_id, worker_id, date, COALESCE(project_id, 0)) WHERE type = 'hour2day_split'").Error
		},
	})
	// v0.7.10 规则中心：把旧班次规则回填为 business_rules，旧表与旧接口继续保留。
	database.Upgrades = append(database.Upgrades, database.Upgrade{
		Version: "0.7.10",
		Name:    "worklog_business_rules",
		Upgrade: func(db *gorm.DB) error {
			return migrateShiftRulesToBusinessRules(db)
		},
	})
	// v0.8.0：补高频查询的复合索引并 ANALYZE。
	// 七维复查实测：记录、未结算汇总、批量判重、结算列表此前只走单列 user_id 索引，
	// 排序还要临时 B 树，几十万行后会明显变慢；sqlite_stat1 也一直是空的（从未 ANALYZE）。
	database.Upgrades = append(database.Upgrades, database.Upgrade{
		Version: "0.8.0",
		Name:    "worklog_hot_query_indexes",
		Upgrade: func(db *gorm.DB) error {
			stmts := []string{
				"CREATE INDEX IF NOT EXISTS idx_work_records_user_date ON work_records(user_id, date)",
				"CREATE INDEX IF NOT EXISTS idx_work_records_user_status_settlement ON work_records(user_id, status, settlement_id)",
				"CREATE INDEX IF NOT EXISTS idx_work_records_worker_settlement_status ON work_records(worker_id, settlement_id, status)",
				"CREATE INDEX IF NOT EXISTS idx_work_records_dedupe ON work_records(user_id, worker_id, date, piece_item_id, source, created_at)",
				"CREATE INDEX IF NOT EXISTS idx_settlements_user_settled_at ON settlements(user_id, settled_at)",
				"CREATE INDEX IF NOT EXISTS idx_advances_worker_date ON advances(worker_id, date)",
			}
			for _, stmt := range stmts {
				if err := db.Exec(stmt).Error; err != nil {
					return err
				}
			}
			// 让 SQLite 拿到真实选择率，否则新索引可能不被优先选中。
			return db.Exec("ANALYZE").Error
		},
	})
	// v0.8.0：清理「借支倒挂」造成的负数付款流水（七维复查发现的高危数据问题）。
	// 早期实现把应付直接当实付，应付为负时写出一条负数流水，工资条会显示「已付 ¥-500.00」。
	// 这里把负数流水置零留痕（不物理删除，保留可追溯性），并把对应结算单的已付归零；
	// 记工与借支本身不动，工人仍欠老板的那部分继续体现在负应付里。
	database.Upgrades = append(database.Upgrades, database.Upgrade{
		Version: "0.8.0",
		Name:    "worklog_negative_settlement_payment_fix",
		Upgrade: func(db *gorm.DB) error {
			return fixNegativeSettlementPayments(db)
		},
	})
	// v0.7.17 幂等键隔离：旧版误把 idempotency_key 建成全局唯一，改为按用户唯一。
	database.Upgrades = append(database.Upgrades, database.Upgrade{
		Version: "0.7.17",
		Name:    "worklog_photo_idempotency_scope",
		Upgrade: func(db *gorm.DB) error {
			if err := db.Exec("DROP INDEX IF EXISTS idx_photo_session_user_key").Error; err != nil {
				return err
			}
			return db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_photo_session_user_key ON photo_attendance_sessions(user_id, idempotency_key)").Error
		},
	})
	// v0.7.16 七维复查收尾：新增请求指纹、申诉快照与真实工天字段，旧二进制不得启动。
	database.Upgrades = append(database.Upgrades, database.Upgrade{
		Version: "0.7.16",
		Name:    "worklog_quality_review_finalize",
		Upgrade: func(db *gorm.DB) error { return nil },
	})
	// v0.7.15 规则中心收尾：旧拍照规则补稳定场次 ID，同时作为降级保护标记。
	database.Upgrades = append(database.Upgrades, database.Upgrade{
		Version: "0.7.15",
		Name:    "worklog_rule_center_finalize",
		Upgrade: func(db *gorm.DB) error {
			return migratePhotoRuleSlotIDs(db)
		},
	})
	// v0.7.13 拍照考勤：确认场次加唯一约束，撤回后允许重新确认。
	database.Upgrades = append(database.Upgrades, database.Upgrade{
		Version: "0.7.13",
		Name:    "worklog_photo_attendance_unique",
		Upgrade: func(db *gorm.DB) error {
			if err := dedupePhotoAttendanceSessions(db); err != nil {
				return err
			}
			return db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_photo_session_confirmed_unique ON photo_attendance_sessions(user_id, COALESCE(team_id, 0), date, slot, COALESCE(project_id, 0)) WHERE status = 'confirmed'").Error
		},
	})
	// 超级管理员（本版新增）：旧版本第一次注册的账号只是 admin。升级时若还没有
	// 超级管理员，就把最早注册的现存账号设为 super_admin；已有则原地不动（幂等）。
	database.Upgrades = append(database.Upgrades, database.Upgrade{
		Version: "0.8.1",
		Name:    "worklog_super_admin",
		Upgrade: func(db *gorm.DB) error { return user.EnsureSuperAdmin(db) },
	})
}

// backfillV06 是 0.6.0 与 0.7.2 两个升级点共用的回填实现，必须保持幂等。
//
// 工钱只把 NULL 当作老列哨兵：0 是合法工钱（例如「0 工钱 + 补贴」的新记录），
// 不能为了兼容旧库把这类行覆盖成 amount_cents。加列后的老行是 NULL，足以明确识别。
func backfillV06(db *gorm.DB) error {
	// 1) 记工：老记录的 amount 全部是纯工钱，补贴/扣款为 0。
	//    休息日 amount_cents = 0，由 amount_cents <> 0 排除，不该回填。
	if err := db.Exec(
		"UPDATE work_records SET wage_cents = amount_cents WHERE wage_cents IS NULL AND amount_cents <> 0",
	).Error; err != nil {
		return err
	}
	// 休息日 amount_cents = 0 不会被上面命中，工钱按 0 补实（NULL 与 0 在展示上
	// 一样，但留 NULL 会让「工钱 = 0」的聚合与校验多一层特殊情况）。
	if err := db.Exec(
		"UPDATE work_records SET wage_cents = 0 WHERE wage_cents IS NULL",
	).Error; err != nil {
		return err
	}
	// 老行的补贴/扣款列同样是 NULL，补成 0，避免 SUM/导出出现空值。
	if err := db.Exec(
		"UPDATE work_records SET subsidy_cents = 0 WHERE subsidy_cents IS NULL",
	).Error; err != nil {
		return err
	}
	if err := db.Exec(
		"UPDATE work_records SET deduct_cents = 0 WHERE deduct_cents IS NULL",
	).Error; err != nil {
		return err
	}
	// 2) 结算单：v0.5.x 的结算语义就是「一次结清并付清」，回填成已付清；
	//    否则新加的已付/尚欠会把整批历史工资条显示成全额欠薪。
	//    哨兵：已付为空或 0，且状态仍是 paid —— 新机制产生的未付/部分付款单
	//    pay_status 是 unpaid/partial，不会被误改。
	if err := db.Exec(
		"UPDATE settlements SET paid_cents = payable_cents WHERE (paid_cents IS NULL OR paid_cents = 0) AND pay_status = ?",
		PayStatusPaid,
	).Error; err != nil {
		return err
	}
	// 3) 借支的历史行 project_id 保持 NULL（未指定工地），行为与升级前一致：
	//    只在按人结算时抵扣，不参与任何按项目结算 —— 无需回填，也不许回填成某个工地。
	return nil
}

// repairWageInvariant 按 amount_cents = wage_cents + subsidy_cents - deduct_cents
// 校正旧回填造成的拆项不一致。只处理四列都非空且等式不成立的行，避免触碰未知旧数据。
func repairWageInvariant(db *gorm.DB) error {
	return db.Exec(`
		UPDATE work_records
		SET wage_cents = amount_cents + deduct_cents - subsidy_cents
		WHERE wage_cents IS NOT NULL
		  AND subsidy_cents IS NOT NULL
		  AND deduct_cents IS NOT NULL
		  AND amount_cents IS NOT NULL
		  AND wage_cents + subsidy_cents - deduct_cents <> amount_cents
	`).Error
}

// fixNegativeSettlementPayments 把历史负数结算流水归零并修正对应结算单。
//
// 为什么不直接删：付款流水是钱的凭据，物理删除等于丢掉「曾经写过这一笔」的证据；
// 这里改成 0 元并把备注改写成说明文字，列表与工资条不再显示负数，也仍能看出历史痕迹。
func fixNegativeSettlementPayments(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var rows []SettlementPayment
		if err := tx.Where("amount_cents < 0").Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			if err := tx.Model(&SettlementPayment{}).Where("id = ?", row.ID).
				Updates(map[string]interface{}{
					"amount_cents": 0,
					"note":         "历史负数付款已归零（借支多于应发，未实际付款）",
				}).Error; err != nil {
				return err
			}
		}
		// 有负数已付的结算单同样归零，否则列表仍显示负已付。
		if err := tx.Model(&Settlement{}).Where("paid_cents < 0").Update("paid_cents", 0).Error; err != nil {
			return err
		}
		return nil
	})
}
