package dao

import (
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"gorm.io/gorm"
)

// ErrUnsupportedSort 表示请求的排序字段不在该列表的白名单里；API 调用方据此发现拼错的字段。
var ErrUnsupportedSort error = &app.RespError{Code: pb.RespCode_RESP_CODE_INVALID, Message: "unsupported sort field"}

// sortColumns 把对外字段名映射到 SQL 表达式。表达式都是常量，不拼接请求里的任何内容。
type sortColumns map[string]string

// applyListSort 给列表查询加排序。
//   - sort 为 nil 或 field 为空：只按 fallback 升序。
//   - field 不在 columns 里：返回 ErrUnsupportedSort。
//   - 否则先按 <表达式> IS NULL 把空值排最后（三种库对 NULL 的默认位置不同），再按表达式升序或降序，
//     最后按 fallback 依次升序，同值时翻页顺序稳定。
func applyListSort(db *gorm.DB, sort *pb.ListSort, columns sortColumns, fallback ...string) (*gorm.DB, error) {
	if field := sort.GetField(); field != "" {
		expr, ok := columns[field]
		if !ok {
			return nil, ErrUnsupportedSort
		}
		direction := " ASC"
		if sort.GetDesc() {
			direction = " DESC"
		}
		db = db.Order(expr + " IS NULL").Order(expr + direction)
	}
	for _, expr := range fallback {
		db = db.Order(expr + " ASC")
	}
	return db, nil
}
