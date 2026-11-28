package models

import (
	"fmt"
	"unicode/utf8"
)

// FRPServiceClientName 只在首次创建时生成节点名与序号，预留后缀所需的名称长度。
func FRPServiceClientName(agentName string, sequence int64) string {
	suffix := fmt.Sprintf("@%d", sequence)
	node := []rune(agentName)
	limit := 255 - utf8.RuneCountInString(suffix)
	if len(node) > limit {
		node = append(node[:limit-1], '…')
	}
	return string(node) + suffix
}
