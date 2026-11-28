package www

import "embed"

// Assets 包含前端构建生成的静态资源，Go 编译前需先运行 pnpm build。
//
//go:embed all:out
var Assets embed.FS
