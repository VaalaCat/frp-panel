package agent

// orphanInterfaceNames 返回 running 中不在 desired 的接口名（保持 running 顺序，跳过空串）。
// 纯函数便于单测：pull 用它决定哪些运行中的接口该被删除（问题 6a）。
func orphanInterfaceNames(running []string, desired map[string]struct{}) []string {
	orphans := make([]string, 0)
	for _, name := range running {
		if name == "" {
			continue
		}
		if _, ok := desired[name]; !ok {
			orphans = append(orphans, name)
		}
	}
	return orphans
}
