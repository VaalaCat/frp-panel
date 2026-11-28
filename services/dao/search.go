package dao

import "strings"

// literalLikePattern returns a contains pattern whose input is treated as literal text.
func literalLikePattern(keyword string) string {
	escaped := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(keyword)
	return "%" + escaped + "%"
}
