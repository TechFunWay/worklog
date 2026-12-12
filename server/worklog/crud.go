package worklog

import (
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"smallgo/server/audit"
	"smallgo/server/response"
	"smallgo/server/utils"
)

func currentUID(c *gin.Context) uint {
	return c.MustGet("userID").(uint)
}

// recordValidationMessage 把员工「没有档案单价」这种常见失败翻译成可操作的提示。
func recordValidationMessage(ac *access, err error) string {
	msg := err.Error()
	if ac != nil && ac.Role == RoleWorker && msg == "请填写大于 0 的单价" {
		return "你的工人档案还没有设置日薪/时薪（或计件项目没有单价），请联系班组长设置后再记工"
	}
	return msg
}

// effectiveRecords 只把已审核通过的记工算进工资、考勤、统计与结算。
// 历史数据（升级前）与老板/组长直接录入的记录 GORM 默认值都是 approved。
func effectiveRecords(q *gorm.DB) *gorm.DB {
	return q.Where("status = ?", RecordStatusApproved)
}

func forbidden(c *gin.Context) {
	response.Error(c, 403, response.CodeForbidden, "没有权限")
}

var datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// validDate 校验日期既要是 YYYY-MM-DD 形状，也要是真实存在的一天。
//
// 只看形状会放过 2026-13-99、2026-02-30 这种日子：它们能落库，却永远落在
// monthRange / BETWEEN 的区间之外 —— 记工记上了、月度统计里就是没有，属于静默丢账；
// 结算期间取 MIN/MAX(date) 也会被这种脏值拉出诡异区间。
// 用「解析后再格式化必须与原串相等」兜住 Go 对越界日期的宽容处理，闰年 2-29 仍然通过。
func validDate(s string) bool {
	if !datePattern.MatchString(s) {
		return false
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return false
	}
	return t.Format("2006-01-02") == s
}

// ---- 工人 / 工地 / 计件项目（同构 CRUD） ----

func listWorkers(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		q := db.Where("user_id = ?", ac.scopeUser())
		if sw, ok := ac.workerScope(); ok {
			q = q.Where("id = ?", sw)
		}
		switch c.Query("status") {
		case "active":
			q = q.Where("status = ?", "active")
		case "archived":
			q = q.Where("status = ?", "archived")
		}
		if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
			like := "%" + kw + "%"
			q = q.Where("name LIKE ? OR phone LIKE ? OR worker_no LIKE ?", like, like, like)
		}
		var items []Worker
		if err := q.Order("status ASC, name ASC").Find(&items).Error; err != nil {
			response.ErrorInternal(c, "查询失败")
			return
		}
		fillWorkerPIIMasks(db, items)
		response.Success(c, items)
	}
}

func createWorker(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		if !canEditArchive(ac) {
			forbidden(c)
			return
		}
		var in Worker
		if err := c.ShouldBindJSON(&in); err != nil {
			response.ErrorBadRequest(c, "参数错误")
			return
		}
		in.Name = strings.TrimSpace(in.Name)
		if in.Name == "" {
			response.ErrorBadRequest(c, "请填写工人姓名")
			return
		}
		if in.DailyWageCents < 0 || in.HourlyWageCents < 0 || in.MonthlyWageCents < 0 || in.SubsidyCents < 0 {
			response.ErrorBadRequest(c, "工资与补贴不能为负数")
			return
		}
		if in.DailyWageCents > maxUnitPriceCents || in.HourlyWageCents > maxUnitPriceCents || in.MonthlyWageCents > maxUnitPriceCents {
			response.ErrorBadRequest(c, "工资数值过大，请核对")
			return
		}
		if in.SubsidyCents > maxSubsidyCents {
			response.ErrorBadRequest(c, "默认补贴数值过大，请核对")
			return
		}
		in.WorkerNo = strings.TrimSpace(in.WorkerNo)
		if len([]rune(in.WorkerNo)) > 20 {
			response.ErrorBadRequest(c, "工号请控制在 20 个字符以内")
			return
		}
		if err := validateIDCard(in.IDCard); err != nil {
			response.ErrorBadRequest(c, err.Error())
			return
		}
		if err := validateBankCard(in.BankCard); err != nil {
			response.ErrorBadRequest(c, err.Error())
			return
		}
		encID, err := piiEncrypt(db, in.IDCard)
		if err != nil {
			response.ErrorInternal(c, "敏感信息加密失败")
			return
		}
		encBank, err := piiEncrypt(db, normalizeBankCard(in.BankCard))
		if err != nil {
			response.ErrorInternal(c, "敏感信息加密失败")
			return
		}
		in.IDCardEnc, in.BankCardEnc = encID, encBank
		in.IDCard, in.BankCard = "", ""
		in.BankName = strings.TrimSpace(in.BankName)
		if in.Status == "" {
			in.Status = "active"
		}
		in.ID = 0
		// 班组模式下老板/组长建档案都归数据集老板，不能落到组长个人账号，
		// 否则记工按数据集校验时找不到这个工人（组长建了也用不了）。
		in.UserID = ac.scopeUser()
		if err := db.Create(&in).Error; err != nil {
			response.ErrorInternal(c, "保存失败")
			return
		}
		// 回显掩码与「已填写」标记，前端不用再请求一次（明文绝不下发）。
		out := []Worker{in}
		fillWorkerPIIMasks(db, out)
		response.Success(c, out[0])
	}
}

func updateWorker(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		if !canEditArchive(ac) {
			forbidden(c)
			return
		}
		var item Worker
		if err := db.Where("user_id = ? AND id = ?", ac.scopeUser(), c.Param("id")).First(&item).Error; err != nil {
			notFound(c, "工人不存在")
			return
		}
		// PII 字段用指针区分「未提供」与「显式清空」：老板只改薪资/备注时
		// 不传 id_card/bank_card，原值必须保留；传空串才表示清空。
		var in struct {
			Worker
			IDCard   *string `json:"id_card"`
			BankCard *string `json:"bank_card"`
		}
		if err := c.ShouldBindJSON(&in); err != nil {
			response.ErrorBadRequest(c, "参数错误")
			return
		}
		if strings.TrimSpace(in.Name) == "" {
			response.ErrorBadRequest(c, "请填写工人姓名")
			return
		}
		if in.DailyWageCents < 0 || in.HourlyWageCents < 0 || in.MonthlyWageCents < 0 || in.SubsidyCents < 0 {
			response.ErrorBadRequest(c, "工资与补贴不能为负数")
			return
		}
		if in.DailyWageCents > maxUnitPriceCents || in.HourlyWageCents > maxUnitPriceCents || in.MonthlyWageCents > maxUnitPriceCents {
			response.ErrorBadRequest(c, "工资数值过大，请核对")
			return
		}
		if in.SubsidyCents > maxSubsidyCents {
			response.ErrorBadRequest(c, "默认补贴数值过大，请核对")
			return
		}
		item.Name = strings.TrimSpace(in.Name)
		item.Phone = in.Phone
		item.Note = in.Note
		item.DailyWageCents = in.DailyWageCents
		item.HourlyWageCents = in.HourlyWageCents
		item.MonthlyWageCents = in.MonthlyWageCents
		item.SubsidyCents = in.SubsidyCents
		item.WorkerNo = strings.TrimSpace(in.WorkerNo)
		if len([]rune(item.WorkerNo)) > 20 {
			response.ErrorBadRequest(c, "工号请控制在 20 个字符以内")
			return
		}
		item.BankName = strings.TrimSpace(in.BankName)
		// 身份证/银行卡只允许老板改。指针为 nil 表示未提供，保留原值；
		// 非 nil（包括空串）才按显式替换/清空处理。
		if ac.isBoss() {
			if in.IDCard != nil {
				if err := validateIDCard(*in.IDCard); err != nil {
					response.ErrorBadRequest(c, err.Error())
					return
				}
				encID, err := piiEncrypt(db, *in.IDCard)
				if err != nil {
					response.ErrorInternal(c, "敏感信息加密失败")
					return
				}
				item.IDCardEnc = encID
			}
			if in.BankCard != nil {
				if err := validateBankCard(*in.BankCard); err != nil {
					response.ErrorBadRequest(c, err.Error())
					return
				}
				encBank, err := piiEncrypt(db, normalizeBankCard(*in.BankCard))
				if err != nil {
					response.ErrorInternal(c, "敏感信息加密失败")
					return
				}
				item.BankCardEnc = encBank
			}
		}
		if in.Status == "active" || in.Status == "archived" {
			item.Status = in.Status
		}
		if err := db.Save(&item).Error; err != nil {
			response.ErrorInternal(c, "保存失败")
			return
		}
		response.Success(c, item)
	}
}

// workerPII 返回某工人身份证/银行卡的完整值（仅老板/管理员）。
//
// 列表接口只给掩码，编辑回填与「工资表代发」导出才需要明文，所以单独开一个
// 显式接口：调用即留痕于访问日志（框架审计），且只对老板开放。
func workerPII(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ac := loadAccess(db, currentUID(c))
		if !ac.isBoss() {
			forbidden(c)
			return
		}
		var w Worker
		if err := db.Where("user_id = ? AND id = ?", ac.scopeUser(), c.Param("id")).First(&w).Error; err != nil {
			notFound(c, "工人不存在")
			return
		}
		idCard, err := piiDecrypt(db, w.IDCardEnc)
		if err != nil {
			response.ErrorInternal(c, "敏感信息读取失败")
			return
		}
		bankCard, err := piiDecrypt(db, w.BankCardEnc)
		if err != nil {
			response.ErrorInternal(c, "敏感信息读取失败")
			return
		}
		// 显式审计读取行为：操作者与 IP 由 audit.Log 从上下文采集，明细只记录
		// 目标与字段范围，绝不写入身份证号/银行卡号明文。
		audit.Log(db, c, "worker_pii_read", "worker", w.ID,
			fmt.Sprintf("owner_user_id=%d fields=id_card,bank_card", ac.scopeUser()))
		response.Success(c, gin.H{
			"worker_no": w.WorkerNo,
			"id_card":   idCard,
			"bank_card": bankCard,
			"bank_name": w.BankName,
		})
	}
}

func deleteWorker(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		if !ac.isBoss() {
			forbidden(c)
			return
		}
		var item Worker
		if err := db.Where("user_id = ? AND id = ?", ac.scopeUser(), c.Param("id")).First(&item).Error; err != nil {
			notFound(c, "工人不存在")
			return
		}
		var nRecords, nAdvances, nCodes int64
		db.Model(&WorkRecord{}).Where("user_id = ? AND worker_id = ?", uid, item.ID).Count(&nRecords)
		db.Model(&Advance{}).Where("user_id = ? AND worker_id = ?", uid, item.ID).Count(&nAdvances)
		db.Model(&EntryCode{}).Where("user_id = ? AND worker_id = ?", uid, item.ID).Count(&nCodes)
		if nRecords+nAdvances > 0 {
			response.ErrorBadRequest(c, "该工人已有记工或借支记录，不能删除，请改为归档")
			return
		}
		if nCodes > 0 {
			response.ErrorBadRequest(c, "该工人被报工码绑定，不能删除，请先修改或删除报工码")
			return
		}
		// 工地单独单价不阻止删除工人，直接一并清掉。
		if err := db.Where("user_id = ? AND worker_id = ?", uid, item.ID).Delete(&ProjectWorkerPrice{}).Error; err != nil {
			response.ErrorInternal(c, "删除失败")
			return
		}
		if err := db.Delete(&item).Error; err != nil {
			response.ErrorInternal(c, "删除失败")
			return
		}
		response.Success(c, gin.H{"ok": true})
	}
}

// ---- 工地 ----

func listProjects(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var items []Project
		ac := loadAccess(db, currentUID(c))
		q := db.Where("user_id = ?", ac.scopeUser())
		if c.Query("status") == "active" {
			q = q.Where("status = ?", "active")
		}
		if err := q.Order("status ASC, name ASC").Find(&items).Error; err != nil {
			response.ErrorInternal(c, "查询失败")
			return
		}
		response.Success(c, items)
	}
}

func createProject(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !canEditArchive(loadAccess(db, currentUID(c))) {
			forbidden(c)
			return
		}
		var in Project
		if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.Name) == "" {
			response.ErrorBadRequest(c, "请填写名称")
			return
		}
		in.ID = 0
		in.UserID = loadAccess(db, currentUID(c)).scopeUser()
		in.Name = strings.TrimSpace(in.Name)
		if in.DayPriceCents < 0 || in.HourPriceCents < 0 || in.SubsidyCents < 0 {
			response.ErrorBadRequest(c, "工地单价与补贴不能为负数")
			return
		}
		if in.DayPriceCents > maxUnitPriceCents || in.HourPriceCents > maxUnitPriceCents {
			response.ErrorBadRequest(c, "工地单价数值过大，请核对")
			return
		}
		if in.SubsidyCents > maxSubsidyCents {
			response.ErrorBadRequest(c, "工地默认补贴数值过大，请核对")
			return
		}
		if in.Status == "" {
			in.Status = "active"
		}
		if err := db.Create(&in).Error; err != nil {
			response.ErrorInternal(c, "保存失败")
			return
		}
		response.Success(c, in)
	}
}

func updateProject(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		if !canEditArchive(loadAccess(db, uid)) {
			forbidden(c)
			return
		}
		uid = loadAccess(db, uid).scopeUser()
		var item Project
		if err := db.Where("user_id = ? AND id = ?", uid, c.Param("id")).First(&item).Error; err != nil {
			notFound(c, "工地不存在")
			return
		}
		var in Project
		if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.Name) == "" {
			response.ErrorBadRequest(c, "请填写名称")
			return
		}
		item.Name = strings.TrimSpace(in.Name)
		item.Note = in.Note
		if in.DayPriceCents < 0 || in.HourPriceCents < 0 || in.SubsidyCents < 0 {
			response.ErrorBadRequest(c, "工地单价与补贴不能为负数")
			return
		}
		if in.DayPriceCents > maxUnitPriceCents || in.HourPriceCents > maxUnitPriceCents {
			response.ErrorBadRequest(c, "工地单价数值过大，请核对")
			return
		}
		if in.SubsidyCents > maxSubsidyCents {
			response.ErrorBadRequest(c, "工地默认补贴数值过大，请核对")
			return
		}
		item.DayPriceCents = in.DayPriceCents
		item.HourPriceCents = in.HourPriceCents
		item.SubsidyCents = in.SubsidyCents
		if in.Status == "active" || in.Status == "archived" {
			item.Status = in.Status
		}
		if err := db.Save(&item).Error; err != nil {
			response.ErrorInternal(c, "保存失败")
			return
		}
		response.Success(c, item)
	}
}

// validateProjectRef 校验「工地选填且必须属于当前数据集」。id 为 nil 或 0 视为不指定。
// 记工、借支、报工码共用这一条口径，避免各处校验松紧不一。
func validateProjectRef(db *gorm.DB, owner uint, id *uint) error {
	if id == nil || *id == 0 {
		return nil
	}
	var n int64
	if err := db.Model(&Project{}).Where("user_id = ? AND id = ?", owner, *id).Count(&n).Error; err != nil {
		return fmt.Errorf("工地校验失败")
	}
	if n == 0 {
		return fmt.Errorf("工地不存在")
	}
	return nil
}

func deleteProject(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		if !canEditArchive(loadAccess(db, uid)) {
			forbidden(c)
			return
		}
		uid = loadAccess(db, uid).scopeUser()
		var item Project
		if err := db.Where("user_id = ? AND id = ?", uid, c.Param("id")).First(&item).Error; err != nil {
			notFound(c, "工地不存在")
			return
		}
		var nRecords, nCodes, nAdvances int64
		db.Model(&WorkRecord{}).Where("user_id = ? AND project_id = ?", uid, item.ID).Count(&nRecords)
		db.Model(&EntryCode{}).Where("user_id = ? AND project_id = ?", uid, item.ID).Count(&nCodes)
		db.Model(&Advance{}).Where("user_id = ? AND project_id = ?", uid, item.ID).Count(&nAdvances)
		if nRecords > 0 {
			response.ErrorBadRequest(c, "该工地已有记工记录，不能删除，请改为归档")
			return
		}
		// 借支挂了工地就必须挡住删除，否则历史记录的项目归属会悬空、按项目对账失真。
		if nAdvances > 0 {
			response.ErrorBadRequest(c, "该工地已有借支记录，不能删除，请改为归档")
			return
		}
		if nCodes > 0 {
			response.ErrorBadRequest(c, "该工地被报工码绑定，不能删除，请先修改或删除报工码")
			return
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Where("user_id = ? AND project_id = ?", uid, item.ID).Delete(&ProjectWorkerPrice{}).Error; err != nil {
				return err
			}
			return tx.Delete(&item).Error
		})
		if err != nil {
			response.ErrorInternal(c, "删除失败")
			return
		}
		response.Success(c, gin.H{"ok": true})
	}
}

// ---- 计件项目 ----

func listPieceItems(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var items []PieceItem
		ac := loadAccess(db, currentUID(c))
		q := db.Where("user_id = ?", ac.scopeUser())
		if c.Query("status") == "active" {
			q = q.Where("status = ?", "active")
		}
		if err := q.Order("status ASC, name ASC").Find(&items).Error; err != nil {
			response.ErrorInternal(c, "查询失败")
			return
		}
		response.Success(c, items)
	}
}

func createPieceItem(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !canEditArchive(loadAccess(db, currentUID(c))) {
			forbidden(c)
			return
		}
		var in PieceItem
		if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.Name) == "" {
			response.ErrorBadRequest(c, "请填写名称")
			return
		}
		in.ID = 0
		// 计件项目也归数据集的老板账号，保证组长建的项目能被记工/报表共用。
		in.UserID = loadAccess(db, currentUID(c)).scopeUser()
		in.Name = strings.TrimSpace(in.Name)
		if in.Unit == "" {
			in.Unit = "个"
		}
		if in.UnitPriceCents <= 0 {
			response.ErrorBadRequest(c, "请填写大于 0 的单价")
			return
		}
		if in.UnitPriceCents > maxUnitPriceCents {
			response.ErrorBadRequest(c, "单价过大，请核对")
			return
		}
		if in.Status == "" {
			in.Status = "active"
		}
		if err := db.Create(&in).Error; err != nil {
			response.ErrorInternal(c, "保存失败")
			return
		}
		response.Success(c, in)
	}
}

func updatePieceItem(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		if !canEditArchive(loadAccess(db, uid)) {
			forbidden(c)
			return
		}
		uid = loadAccess(db, uid).scopeUser()
		var item PieceItem
		if err := db.Where("user_id = ? AND id = ?", uid, c.Param("id")).First(&item).Error; err != nil {
			notFound(c, "计件项目不存在")
			return
		}
		var in PieceItem
		if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.Name) == "" {
			response.ErrorBadRequest(c, "请填写名称")
			return
		}
		item.Name = strings.TrimSpace(in.Name)
		item.Unit = in.Unit
		if item.Unit == "" {
			item.Unit = "个"
		}
		if in.UnitPriceCents <= 0 {
			response.ErrorBadRequest(c, "请填写大于 0 的单价")
			return
		}
		if in.UnitPriceCents > maxUnitPriceCents {
			response.ErrorBadRequest(c, "单价过大，请核对")
			return
		}
		item.UnitPriceCents = in.UnitPriceCents
		item.Note = in.Note
		if in.Status == "active" || in.Status == "archived" {
			item.Status = in.Status
		}
		if err := db.Save(&item).Error; err != nil {
			response.ErrorInternal(c, "保存失败")
			return
		}
		response.Success(c, item)
	}
}

func deletePieceItem(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		if !canEditArchive(loadAccess(db, uid)) {
			forbidden(c)
			return
		}
		uid = loadAccess(db, uid).scopeUser()
		var nRecords, nCodes int64
		db.Model(&WorkRecord{}).Where("user_id = ? AND piece_item_id = ?", uid, c.Param("id")).Count(&nRecords)
		db.Model(&EntryCode{}).Where("user_id = ? AND piece_item_id = ?", uid, c.Param("id")).Count(&nCodes)
		if nRecords > 0 {
			response.ErrorBadRequest(c, "该计件项目已有记工记录，不能删除，请改为归档")
			return
		}
		if nCodes > 0 {
			response.ErrorBadRequest(c, "该计件项目被报工码绑定，不能删除，请先修改或删除报工码")
			return
		}
		res := db.Where("user_id = ? AND id = ?", uid, c.Param("id")).Delete(&PieceItem{})
		if res.Error != nil {
			response.ErrorInternal(c, "删除失败")
			return
		}
		if res.RowsAffected == 0 {
			notFound(c, "计件项目不存在")
			return
		}
		response.Success(c, gin.H{"ok": true})
	}
}

// ---- 记工 ----

type recordInput struct {
	WorkerID       uint   `json:"worker_id"`
	ProjectID      *uint  `json:"project_id"`
	PieceItemID    *uint  `json:"piece_item_id"`
	Date           string `json:"date"`
	Type           string `json:"type"`
	Quantity       string `json:"quantity"`
	NormalHours    string `json:"normal_hours"`
	OvertimeHours  string `json:"overtime_hours"`
	UnitPriceCents *int64 `json:"unit_price_cents"`
	Note           string `json:"note"`
	// 补贴/扣款用指针区分「没传」与「传了 0」：没传=服务端按档案默认带出，
	// 传 0=老板明确表示这笔不要补贴（半天班最常见的说法）。
	SubsidyCents *int64 `json:"subsidy_cents"`
	DeductCents  *int64 `json:"deduct_cents"`
	SubsidyNote  string `json:"subsidy_note"`
	// 小时折天专用：班次规则 ID（必填）；工时与折合天数由服务端算，不接受前端传入。
	ShiftRuleID       *uint   `json:"shift_rule_id"`
	RuleID            *uint   `json:"rule_id"`
	ExpectedUpdatedAt *string `json:"expected_updated_at"`
}

// validateRecordInput 校验并填充记录字段（不含 UserID/ID）。
func validateRecordInput(db *gorm.DB, uid uint, teamID *uint, in *recordInput, rec *WorkRecord, old ...*WorkRecord) error {
	if !validDate(in.Date) {
		return fmt.Errorf("日期格式应为 YYYY-MM-DD")
	}
	if in.Type != TypeDay && in.Type != TypeHour && in.Type != TypePiece && in.Type != TypeRest && in.Type != TypeHour2Day && in.Type != TypeHour2DaySplit {
		return fmt.Errorf("记工类型不正确")
	}
	var worker Worker
	if err := db.Where("user_id = ? AND id = ?", uid, in.WorkerID).First(&worker).Error; err != nil {
		return fmt.Errorf("工人不存在")
	}
	if worker.Status != "active" {
		return fmt.Errorf("工人已归档，请先恢复")
	}

	rec.WorkerID = worker.ID
	rec.Date = in.Date
	rec.Type = in.Type
	rec.Note = in.Note
	rec.ProjectID = nil
	rec.PieceItemID = nil
	// 切换记工类型时清理旧快照，避免把 hour2day 的折算字段带到工时统计。
	rec.ShiftRuleID = nil
	rec.ShiftRuleName = ""
	rec.HoursPerDay = ""
	rec.ConvertedDays = ""
	rec.OvertimeHours = ""
	rec.OvertimeDays = ""
	rec.OvertimeMultiplier = ""
	rec.NormalHours = ""
	rec.NormalHoursPerDay = ""
	rec.OvertimeHoursPerDay = ""
	rec.NormalDays = 0
	rec.OvertimeDayCount = 0
	rec.TotalDays = 0
	rec.RoundingMode = ""
	rec.RuleID = nil
	rec.RuleVersion = 0
	rec.RuleSnapshot = ""

	// 工地提前校验：休息记录也要带工地（按工地看考勤依赖它），
	// 同时工地也是「工地单价」的来源，价格解析要用到。
	var project *Project
	if in.ProjectID != nil && *in.ProjectID > 0 {
		var p Project
		if err := db.Where("user_id = ? AND id = ?", uid, *in.ProjectID).First(&p).Error; err != nil {
			return fmt.Errorf("工地不存在")
		}
		project = &p
		rec.ProjectID = in.ProjectID
	}

	// 休息：不计钱，补贴与扣款也一并清零（休息日不该出现任何金额项）。
	// 注意：同一天允许「半天记工 + 半天休息」并存（考勤导出按行展示），
	// 但统计口径必须保证一天只算一类，见考勤网格的休息计数。
	if in.Type == TypeRest {
		rec.Quantity = "0"
		rec.UnitPriceCents = 0
		rec.WageCents = 0
		rec.SubsidyCents = 0
		rec.SubsidyNote = ""
		rec.DeductCents = 0
		rec.AmountCents = 0
		return nil
	}

	if len(old) > 0 && canPreserveRuleSnapshot(old[0], in) {
		return validatePreservedRuleInput(db, uid, in, rec, old[0], worker, project)
	}

	if in.Type == TypeHour2DaySplit {
		if strings.TrimSpace(in.Quantity) != "" {
			return fmt.Errorf("该记录为工时统计类型，当前客户端版本过低，请刷新页面或升级到最新版本后编辑")
		}
		return validateHour2DaySplitInput(db, uid, teamID, in, rec, worker, project)
	}

	q, err := parseQuantity(in.Quantity)
	if err != nil {
		return err
	}
	if !quantityMultipleOK(in.Type, q) {
		switch in.Type {
		case TypeDay:
			return fmt.Errorf("点工数量需为 0.5 的整数倍")
		case TypeHour:
			return fmt.Errorf("点时数量需为 0.25 的整数倍")
		default:
			return fmt.Errorf("计件数量需为整数")
		}
	}

	// 小时折天：先解析班次规则，工时与折合天数都走它。
	// 数量在这里是「原始工时」，不受 0.5/0.25 步进约束（工时可以是 6.5 这种）。
	var shiftRule *ShiftRule
	if in.Type == TypeHour2Day {
		if in.ShiftRuleID == nil || *in.ShiftRuleID == 0 {
			return fmt.Errorf("小时折天需选择班次")
		}
		var sr ShiftRule
		if err := db.Where("user_id = ? AND id = ?", uid, *in.ShiftRuleID).First(&sr).Error; err != nil {
			return fmt.Errorf("班次规则不存在")
		}
		if !sr.Enabled {
			return fmt.Errorf("该班次已停用，请换一个")
		}
		br, err := businessRuleForShiftRule(db, uid, teamID, rec.ProjectID, &worker.ID, in.Date, &sr)
		if err != nil {
			return err
		}
		if br != nil {
			rec.RuleID, rec.RuleVersion, rec.RuleSnapshot = ruleSnapshotFields(br)
		}
		shiftRule = &sr
	}

	// 计件项目先解析：既做存在性校验，也是计件单价的默认来源。
	var pieceItem PieceItem
	if in.Type == TypePiece {
		if in.PieceItemID == nil || *in.PieceItemID <= 0 {
			return fmt.Errorf("计件记录需选择计件项目")
		}
		if err := db.Where("user_id = ? AND id = ?", uid, *in.PieceItemID).First(&pieceItem).Error; err != nil {
			return fmt.Errorf("计件项目不存在")
		}
	}

	// 生效价与默认补贴：单价沿用「工地单独价 > 工地默认价 > 工人单价」四层链
	// （点工月薪工按记工日期所在月天数折算，缺勤不记工即自然扣款），计件仍按
	// 计件项目单价。补贴/扣款与单价解耦——粉丝反馈「补贴算进单价里，半天班没补贴
	// 就得改单价，不方便快速记工」，规则见 docs/06 §5。
	rates := effectiveRates(db, uid, worker, project, in.Date)
	price := int64(0)
	if in.UnitPriceCents != nil {
		price = *in.UnitPriceCents
	} else if in.Type == TypePiece {
		price = pieceItem.UnitPriceCents
	} else {
		switch in.Type {
		case TypeDay:
			price = rates.Daily
		case TypeHour:
			price = rates.Hourly
		case TypeHour2Day:
			// 小时折天按**日单价**计价（粉丝要的就是没有小数的日薪口径）。
			price = rates.Daily
		}
	}
	if price <= 0 {
		return fmt.Errorf("请填写大于 0 的单价")
	}
	if price > maxUnitPriceCents {
		return fmt.Errorf("单价过大，请核对")
	}

	// 补贴：手填（含显式 0）最优先；没传才按档案带默认值。
	// 自动带默认值有三个前提：非计件（计件按件算钱，按出勤日的补贴语义不符）、
	// 数量 ≥ 1 个工（半天默认不带，不替老板猜「半天管不管饭」）、档案上确实配了。
	subsidy := int64(0)
	if in.SubsidyCents != nil {
		subsidy = *in.SubsidyCents
	} else if in.Type != TypePiece && rates.Subsidy > 0 && q.Cmp(big.NewRat(1, 1)) >= 0 {
		subsidy = rates.Subsidy
	}
	deduct := int64(0)
	if in.DeductCents != nil {
		deduct = *in.DeductCents
	}
	subsidyNote := in.SubsidyNote
	if subsidy == 0 && deduct == 0 {
		subsidyNote = "" // 没有补贴/扣款时不留孤立的说明文字
	}

	// 金额一律走唯一入口：AmountCents = 工钱 + 补贴 − 扣款，
	// 下游所有 SUM(amount_cents) 因此自动含补贴，不需要逐处改写。
	var wage int64
	if in.Type == TypeHour2Day && shiftRule != nil {
		// 小时折天：工钱 = (工时 ÷ 折算基数) × 日单价（+ 加班部分），
		// 全程有理数精确计算，只有最后一步四舍五入到分。
		hpd, err := hoursPerDayRat(shiftRule.HoursPerDay)
		if err != nil {
			return fmt.Errorf("班次折算基数不正确：%s", err.Error())
		}
		var otAfter, otMul *big.Rat
		if strings.TrimSpace(shiftRule.OvertimeAfterHours) != "" {
			if r, ok := parsePositiveRat(shiftRule.OvertimeAfterHours); ok {
				otAfter = r
			}
		}
		if strings.TrimSpace(shiftRule.OvertimeMultiplier) != "" {
			if r, ok := parsePositiveRat(shiftRule.OvertimeMultiplier); ok {
				otMul = r
			}
		}
		var baseDays, otDays *big.Rat
		wage, baseDays, otDays, err = computeHour2DayWage(q, hpd, price, otAfter, otMul)
		if err != nil {
			return err
		}
		total, err := checkedAmountTotal(wage, subsidy, deduct)
		if err != nil {
			return err
		}
		if total < 0 {
			return fmt.Errorf("扣款大于工钱，请改用借支或结算调整项记录")
		}
		rec.Quantity = normalizeQuantity(q)
		rec.UnitPriceCents = price
		rec.WageCents = wage
		rec.SubsidyCents = subsidy
		rec.SubsidyNote = limitRunes(strings.TrimSpace(subsidyNote), 40)
		rec.DeductCents = deduct
		rec.AmountCents = total
		sid := shiftRule.ID
		rec.ShiftRuleID = &sid
		rec.ShiftRuleName = shiftRule.Name
		rec.HoursPerDay = shiftRule.HoursPerDay
		rec.ConvertedDays = formatDays(baseDays)
		if otDays != nil && otDays.Sign() > 0 {
			rec.OvertimeDays = formatDays(otDays)
		}
		rec.OvertimeMultiplier = shiftRule.OvertimeMultiplier
		return nil
	}
	wage, total, err := recordAmountCents(q, price, subsidy, deduct)
	if err != nil {
		return err
	}

	rec.Quantity = normalizeQuantity(q)
	rec.UnitPriceCents = price
	rec.WageCents = wage
	rec.SubsidyCents = subsidy
	rec.SubsidyNote = limitRunes(strings.TrimSpace(subsidyNote), 40)
	rec.DeductCents = deduct
	rec.AmountCents = total

	if in.Type == TypePiece {
		rec.PieceItemID = in.PieceItemID
	}
	return nil
}

// dayWorkerRow 出勤日视图的每一行：工人 + 当日记录与小计。
type dayWorkerRow struct {
	Worker
	Records     []WorkRecord `json:"records"`
	AmountCents int64        `json:"amount_cents"`
	Days        string       `json:"days"`
	Hours       string       `json:"hours"`
	Pieces      string       `json:"pieces"`
	RecordCount int          `json:"record_count"`
	// 待审核/被驳回单独计数：不计入上面的工资合计，前端用徽标提示。
	PendingCount       int   `json:"pending_count"`
	PendingAmountCents int64 `json:"pending_amount_cents"`
	RejectedCount      int   `json:"rejected_count"`
}

func recordsByDate(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		dsUID := ac.scopeUser()
		date := c.Query("date")
		if !validDate(date) {
			response.ErrorBadRequest(c, "日期格式应为 YYYY-MM-DD")
			return
		}
		// 工地上下文（记工页切换器）：不传=全部；none=未分工地；数字=指定工地。
		pf, ok := parseProjectFilter(c)
		if !ok {
			response.ErrorBadRequest(c, "project_id 参数不正确")
			return
		}
		// 当日出过工的已归档工人也要展示出来（按当前工地过滤后的记录）。
		var touchedIDs []uint
		tq := db.Model(&WorkRecord{}).Select("DISTINCT worker_id").
			Where("user_id = ? AND date = ?", dsUID, date)
		tq = pf.apply(tq)
		tq.Scan(&touchedIDs)

		workerQ := db.Where("user_id = ? AND (status = ? OR id IN ?)", dsUID, "active", touchedIDs)
		if sw, ok := ac.workerScope(); ok {
			workerQ = db.Where("id = ?", sw)
		}
		var workers []Worker
		if err := workerQ.Order("status DESC, name ASC").Find(&workers).Error; err != nil {
			response.ErrorInternal(c, "查询失败")
			return
		}
		var records []WorkRecord
		rq := db.Where("user_id = ? AND date = ?", dsUID, date)
		rq = pf.apply(rq)
		rq.Order("created_at ASC").Find(&records)
		fillRecordNames(db, records)

		byWorker := map[uint][]WorkRecord{}
		for _, r := range records {
			byWorker[r.WorkerID] = append(byWorker[r.WorkerID], r)
		}
		rows := make([]dayWorkerRow, 0, len(workers))
		for _, w := range workers {
			recs := byWorker[w.ID]
			if recs == nil {
				recs = []WorkRecord{}
			}
			row := dayWorkerRow{Worker: w, Records: recs}
			var days, hours, pieces float64
			for _, r := range row.Records {
				switch r.Status {
				case RecordStatusPending:
					row.PendingCount++
					row.PendingAmountCents += r.AmountCents
					continue
				case RecordStatusRejected:
					row.RejectedCount++
					continue
				}
				row.AmountCents += r.AmountCents
				row.RecordCount++
				switch r.Type {
				case TypeDay:
					days += parseFloat(r.Quantity)
				case TypeHour:
					hours += parseFloat(r.Quantity)
				case TypeHour2Day:
					days += parseFloat(r.ConvertedDays)
					hours += parseFloat(r.Quantity)
				case TypeHour2DaySplit:
					days += float64(r.TotalDays)
					hours += parseFloat(r.Quantity)
				case TypePiece:
					pieces += parseFloat(r.Quantity)
				}
			}
			row.Days = trimFloat(days)
			row.Hours = trimFloat(hours)
			row.Pieces = trimFloat(pieces)
			rows = append(rows, row)
		}
		response.Success(c, gin.H{"date": date, "project_id": pf.echoID(), "workers": rows})
	}
}

func listRecords(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		q := db.Model(&WorkRecord{}).Where("work_records.user_id = ?", ac.scopeUser())
		if sw, ok := ac.workerScope(); ok {
			q = q.Where("worker_id = ?", sw)
		} else if v := c.Query("worker_id"); v != "" {
			q = q.Where("worker_id = ?", v)
		}
		if v := c.Query("project_id"); v != "" {
			q = q.Where("project_id = ?", v)
		}
		if v := c.Query("type"); v != "" {
			q = q.Where("type = ?", v)
		}
		if v := c.Query("status"); v == RecordStatusPending || v == RecordStatusApproved || v == RecordStatusRejected {
			q = q.Where("status = ?", v)
		}
		if v := c.Query("source"); v != "" {
			q = q.Where("source = ?", v)
		}
		if v := c.Query("settled"); v == "0" {
			q = q.Where("settlement_id IS NULL")
		} else if v == "1" {
			q = q.Where("settlement_id IS NOT NULL")
		}
		if v := c.Query("start"); validDate(v) {
			q = q.Where("date >= ?", v)
		}
		if v := c.Query("end"); validDate(v) {
			q = q.Where("date <= ?", v)
		}
		var total int64
		q.Count(&total)
		page, pageSize := utils.NormalizePage(utils.Atoi(c.Query("page"), 1), utils.Atoi(c.Query("page_size"), 20))
		var items []WorkRecord
		if err := q.Order("date DESC, id DESC").Offset(utils.Offset(page, pageSize)).Limit(pageSize).Find(&items).Error; err != nil {
			response.ErrorInternal(c, "查询失败")
			return
		}
		fillRecordNames(db, items)
		response.SuccessPage(c, items, total, page, pageSize)
	}
}

// fillRecordNamesOne 填充单条记录的展示字段（工人/工地/计件项目名）。
//
// 别再写 fillRecordNames(db, []WorkRecord{rec})：切片字面量拷贝了一份 rec，
// 名字填进的是那份拷贝，响应出来的 worker_name / project_name 仍是空 ——
// v0.6.0 给借支加 project_name 时被端到端测试抓出来，这里一次性修掉。
func fillRecordNamesOne(db *gorm.DB, rec *WorkRecord) {
	one := []WorkRecord{*rec}
	fillRecordNames(db, one)
	*rec = one[0]
}

// fillAdvanceNamesOne 同上，单条借支的工人姓名与归属工地名。
func fillAdvanceNamesOne(db *gorm.DB, item *Advance) {
	one := []Advance{*item}
	fillAdvanceNames(db, one)
	*item = one[0]
}

func fillRecordNames(db *gorm.DB, records []WorkRecord) {
	if len(records) == 0 {
		return
	}
	var workerIDs, projectIDs, pieceIDs []uint
	for _, r := range records {
		workerIDs = append(workerIDs, r.WorkerID)
		if r.ProjectID != nil {
			projectIDs = append(projectIDs, *r.ProjectID)
		}
		if r.PieceItemID != nil {
			pieceIDs = append(pieceIDs, *r.PieceItemID)
		}
	}
	workerNames := map[uint]string{}
	var workers []Worker
	db.Where("id IN ?", workerIDs).Find(&workers)
	for _, w := range workers {
		workerNames[w.ID] = w.Name
	}
	projectNames := map[uint]string{}
	if len(projectIDs) > 0 {
		var projects []Project
		db.Where("id IN ?", projectIDs).Find(&projects)
		for _, p := range projects {
			projectNames[p.ID] = p.Name
		}
	}
	pieceInfo := map[uint]*PieceItem{}
	if len(pieceIDs) > 0 {
		var pieces []PieceItem
		db.Where("id IN ?", pieceIDs).Find(&pieces)
		for i := range pieces {
			pieceInfo[pieces[i].ID] = &pieces[i]
		}
	}
	for i := range records {
		records[i].WorkerName = workerNames[records[i].WorkerID]
		if records[i].ProjectID != nil {
			records[i].ProjectName = projectNames[*records[i].ProjectID]
		}
		if records[i].PieceItemID != nil {
			if p := pieceInfo[*records[i].PieceItemID]; p != nil {
				records[i].PieceName = p.Name
				records[i].PieceUnit = p.Unit
			}
		}
	}
}

func createRecord(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		var in recordInput
		if err := c.ShouldBindJSON(&in); err != nil {
			response.ErrorBadRequest(c, "参数错误")
			return
		}
		if sw, ok := ac.workerScope(); ok {
			in.WorkerID = sw // 员工只能给自己记工
		}
		// 非老板记工一律不许自带钱数：员工带价等于绕过审核自行抬价；
		// 组长按权限表「档案查看为主」，不能改工资，记工时手填一个更高的价就是同一条通道。
		// 单价一律由工人档案与工地价、计件按项目单价带出；补贴扣款只能由老板审核后调整。
		if !ac.isBoss() {
			in.UnitPriceCents = nil
			in.SubsidyCents = nil
			in.DeductCents = nil
			in.SubsidyNote = ""
		}
		dsUID := ac.scopeUser()
		var rec WorkRecord
		if err := validateRecordInput(db, dsUID, ac.TeamID, &in, &rec); err != nil {
			response.ErrorBadRequest(c, recordValidationMessage(ac, err))
			return
		}
		if in.Type == TypeHour2DaySplit {
			existing, err := findHour2DaySplitRecord(db, dsUID, rec.WorkerID, rec.Date, rec.ProjectID, 0)
			if err != nil {
				response.ErrorInternal(c, "检查工时记录失败")
				return
			}
			if existing != nil {
				response.Error(c, http.StatusConflict, response.CodeBadRequest, "该工人当天该工地已有工时统计记录，请在详情中编辑合并")
				return
			}
		}
		rec.UserID = dsUID
		rec.CreatedBy = uid
		rec.Source = RecordSourceManual
		// 员工提交的记工按班组开关先落待审核；老板/组长代记直接生效。
		rec.Status = RecordStatusApproved
		if ac.Role == RoleWorker && ac.ReviewRequired {
			rec.Status = RecordStatusPending
			var w Worker
			if err := db.Select("name").Where("id = ?", rec.WorkerID).First(&w).Error; err == nil {
				rec.SubmitterName = w.Name
			}
		}
		if err := db.Create(&rec).Error; err != nil {
			if in.Type == TypeHour2DaySplit && strings.Contains(err.Error(), "idx_work_records_hour2day_split_unique") {
				response.Error(c, http.StatusConflict, response.CodeBadRequest, "该工人当天该工地已有工时统计记录，请合并到原记录")
				return
			}
			response.ErrorInternal(c, "保存失败")
			return
		}
		fillRecordNamesOne(db, &rec)
		response.Success(c, rec)
	}
}

func updateRecord(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		dsUID := ac.scopeUser()
		var rec WorkRecord
		if err := db.Where("user_id = ? AND id = ?", dsUID, c.Param("id")).First(&rec).Error; err != nil {
			notFound(c, "记录不存在")
			return
		}
		if sw, ok := ac.workerScope(); ok {
			if rec.WorkerID != sw {
				forbidden(c)
				return
			}
			if rec.Status != RecordStatusPending {
				response.ErrorBadRequest(c, "该记工已审核，不能修改；请联系班组长")
				return
			}
		}
		if rec.SettlementID != nil {
			response.ErrorBadRequest(c, "该记录已结算，不能修改")
			return
		}
		var in recordInput
		if err := c.ShouldBindJSON(&in); err != nil {
			response.ErrorBadRequest(c, "参数错误")
			return
		}
		if in.ExpectedUpdatedAt != nil {
			expected, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*in.ExpectedUpdatedAt))
			if err != nil || !rec.UpdatedAt.Equal(expected) {
				response.Error(c, http.StatusConflict, response.CodeBadRequest, "该记录已被其它页面修改，请刷新后重试")
				return
			}
		}
		if sw, ok := ac.workerScope(); ok {
			in.WorkerID = sw
		}
		// 与新建记工一致：非老板改记工也不能自带钱数（组长不能靠改单价抬工资）。
		if !ac.isBoss() {
			in.UnitPriceCents = nil
			in.SubsidyCents = nil
			in.DeductCents = nil
			in.SubsidyNote = ""
		}
		oldRec := rec
		if err := validateRecordInput(db, dsUID, ac.TeamID, &in, &rec, &oldRec); err != nil {
			response.ErrorBadRequest(c, recordValidationMessage(ac, err))
			return
		}
		if in.Type == TypeHour2DaySplit {
			existing, err := findHour2DaySplitRecord(db, dsUID, rec.WorkerID, rec.Date, rec.ProjectID, rec.ID)
			if err != nil {
				response.ErrorInternal(c, "检查工时记录失败")
				return
			}
			if existing != nil {
				response.Error(c, http.StatusConflict, response.CodeBadRequest, "该工人当天该工地已有工时统计记录，请合并到原记录")
				return
			}
		}
		// 班组长修正被驳回的记录后直接视为审核通过，免得再走一遍审核。
		if rec.Status == RecordStatusRejected {
			rec.Status = RecordStatusApproved
			rec.ReviewedBy = &uid
			now := time.Now()
			rec.ReviewedAt = &now
			rec.ReviewNote = "班组长修改后生效"
		}
		res := db.Model(&WorkRecord{}).Where("id = ? AND user_id = ? AND updated_at = ?", rec.ID, dsUID, oldRec.UpdatedAt).Select("*").Updates(&rec)
		if res.Error != nil {
			if in.Type == TypeHour2DaySplit && strings.Contains(res.Error.Error(), "idx_work_records_hour2day_split_unique") {
				response.Error(c, http.StatusConflict, response.CodeBadRequest, "该工人当天该工地已有工时统计记录，请合并到原记录")
				return
			}
			response.ErrorInternal(c, "保存失败")
			return
		}
		if res.RowsAffected == 0 {
			response.Error(c, http.StatusConflict, response.CodeBadRequest, "该记录已被其它页面修改，请刷新后重试")
			return
		}
		fillRecordNamesOne(db, &rec)
		response.Success(c, rec)
	}
}

func deleteRecord(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		dsUID := ac.scopeUser()
		var rec WorkRecord
		if err := db.Where("user_id = ? AND id = ?", dsUID, c.Param("id")).First(&rec).Error; err != nil {
			notFound(c, "记录不存在")
			return
		}
		if sw, ok := ac.workerScope(); ok {
			if rec.WorkerID != sw {
				forbidden(c)
				return
			}
			if rec.Status == RecordStatusApproved {
				response.ErrorBadRequest(c, "该记工已审核通过，不能删除；请联系班组长")
				return
			}
		}
		if rec.SettlementID != nil {
			response.ErrorBadRequest(c, "该记录已结算，不能删除；如需调整请先撤销结算")
			return
		}
		if err := db.Delete(&rec).Error; err != nil {
			response.ErrorInternal(c, "删除失败")
			return
		}
		response.Success(c, gin.H{"ok": true})
	}
}

// ---- 借支 ----

type advanceInput struct {
	WorkerID uint   `json:"worker_id"`
	Date     string `json:"date"`
	// ProjectID 选填（v0.6.0）：这笔借支算在哪个工地上。
	// NULL = 未指定工地，只在按人结算时抵扣，不参与按项目结算（见 docs/06 §4.2）。
	ProjectID   *uint  `json:"project_id"`
	AmountCents int64  `json:"amount_cents"`
	Method      string `json:"method"`
	Note        string `json:"note"`
}

func listAdvances(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		// 工地筛选解析提前：非法值直接 400，不进入下面的查询构造
		pf, ok := parseProjectFilter(c)
		if !ok {
			response.ErrorBadRequest(c, "project_id 参数不正确")
			return
		}
		// 每次聚合都起一条全新查询：GORM 的 *gorm.DB 带着上一次的 Select/Group 会污染
		// 下一次统计（v0.7.17 修月度统计出勤天时踩过），所以这里用闭包按需重建。
		buildQ := func() *gorm.DB {
			q := db.Model(&Advance{}).Where("advances.user_id = ?", ac.scopeUser())
			if sw, ok := ac.workerScope(); ok {
				q = q.Where("worker_id = ?", sw)
			} else if v := c.Query("worker_id"); v != "" {
				q = q.Where("worker_id = ?", v)
			}
			q = pf.apply(q)
			if v := c.Query("start"); validDate(v) {
				q = q.Where("date >= ?", v)
			}
			if v := c.Query("end"); validDate(v) {
				q = q.Where("date <= ?", v)
			}
			return q
		}
		var total int64
		buildQ().Count(&total)
		// 筛选总额：必须按筛选条件在 SQL 层聚合。前端只加当前页会误导老板（翻页后金额变小）。
		var amountTotal int64
		if err := buildQ().Select("COALESCE(SUM(amount_cents),0)").Scan(&amountTotal).Error; err != nil {
			response.ErrorInternal(c, "查询失败")
			return
		}
		page, pageSize := utils.NormalizePage(utils.Atoi(c.Query("page"), 1), utils.Atoi(c.Query("page_size"), 20))
		var items []Advance
		if err := buildQ().Order("date DESC, id DESC").Offset(utils.Offset(page, pageSize)).Limit(pageSize).Find(&items).Error; err != nil {
			response.ErrorInternal(c, "查询失败")
			return
		}
		fillAdvanceNames(db, items)
		response.Success(c, gin.H{
			"items": items, "total": total, "page": page, "pageSize": pageSize,
			"amount_total_cents": amountTotal,
		})
	}
}

// fillAdvanceNames 批量补展示字段：工人姓名 + 工地名（一次 IN 查询，不逐条查）。
func fillAdvanceNames(db *gorm.DB, items []Advance) {
	if len(items) == 0 {
		return
	}
	ids := make([]uint, 0, len(items))
	for _, a := range items {
		ids = append(ids, a.WorkerID)
	}
	var workers []Worker
	db.Where("id IN ?", ids).Find(&workers)
	names := map[uint]string{}
	for _, w := range workers {
		names[w.ID] = w.Name
	}
	var pids []uint
	for _, a := range items {
		if a.ProjectID != nil {
			pids = append(pids, *a.ProjectID)
		}
	}
	projNames := map[uint]string{}
	if len(pids) > 0 {
		var projects []Project
		db.Where("id IN ?", pids).Find(&projects)
		for _, p := range projects {
			projNames[p.ID] = p.Name
		}
	}
	for i := range items {
		items[i].WorkerName = names[items[i].WorkerID]
		if items[i].ProjectID != nil {
			items[i].ProjectName = projNames[*items[i].ProjectID]
		}
	}
}

func createAdvance(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		if !canEditArchive(ac) {
			forbidden(c)
			return
		}
		uid = ac.scopeUser()
		var in advanceInput
		if err := c.ShouldBindJSON(&in); err != nil {
			response.ErrorBadRequest(c, "参数错误")
			return
		}
		if !validDate(in.Date) {
			response.ErrorBadRequest(c, "日期格式应为 YYYY-MM-DD")
			return
		}
		if in.AmountCents <= 0 {
			response.ErrorBadRequest(c, "借支金额需大于 0")
			return
		}
		var worker Worker
		if err := db.Where("user_id = ? AND id = ?", uid, in.WorkerID).First(&worker).Error; err != nil {
			response.ErrorBadRequest(c, "工人不存在")
			return
		}
		if in.AmountCents > maxUnitPriceCents {
			response.ErrorBadRequest(c, "借支金额过大，请核对")
			return
		}
		// 借支归属的工地必须属于当前数据集（选填，NULL=未指定工地）。
		if err := validateProjectRef(db, uid, in.ProjectID); err != nil {
			response.ErrorBadRequest(c, err.Error())
			return
		}
		if in.Method == "" {
			in.Method = "cash"
		}
		item := Advance{
			UserID: uid, WorkerID: in.WorkerID, ProjectID: in.ProjectID, Date: in.Date,
			AmountCents: in.AmountCents, Method: in.Method, Note: in.Note,
			CreatedBy: currentUID(c),
		}
		if err := db.Create(&item).Error; err != nil {
			response.ErrorInternal(c, "保存失败")
			return
		}
		fillAdvanceNamesOne(db, &item)
		response.Success(c, item)
	}
}

func deleteAdvance(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := currentUID(c)
		ac := loadAccess(db, uid)
		if !canEditArchive(ac) {
			forbidden(c)
			return
		}
		uid = ac.scopeUser()
		var item Advance
		if err := db.Where("user_id = ? AND id = ?", uid, c.Param("id")).First(&item).Error; err != nil {
			notFound(c, "借支记录不存在")
			return
		}
		if item.SettlementID != nil {
			response.ErrorBadRequest(c, "该借支已结算，不能删除；如需调整请先撤销结算")
			return
		}
		if err := db.Delete(&item).Error; err != nil {
			response.ErrorInternal(c, "删除失败")
			return
		}
		response.Success(c, gin.H{"ok": true})
	}
}
