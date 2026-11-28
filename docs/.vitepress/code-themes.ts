// 代码高亮配色贴合站点的暖灰纸面：关键字用信号蓝的深浅变体，字符串偏橄榄，常量偏琥珀，
// 函数、类型和配置键偏青；注释和标点退到弱墨色。浅色版在白底、深色版在 #22201e 上都满足 AA 对比度。
interface CodePalette {
  foreground: string
  background: string
  comment: string
  punctuation: string
  keyword: string
  string: string
  constant: string
  entity: string
  variable: string
  invalid: string
}

function createCodeTheme(name: string, type: "light" | "dark", palette: CodePalette) {
  return {
    name,
    type,
    colors: {
      "editor.background": palette.background,
      "editor.foreground": palette.foreground,
    },
    tokenColors: [
      { settings: { foreground: palette.foreground } },
      {
        scope: ["comment", "punctuation.definition.comment", "string.comment"],
        settings: { foreground: palette.comment, fontStyle: "italic" },
      },
      {
        scope: [
          "punctuation",
          "meta.brace",
          "keyword.operator",
          "punctuation.separator",
          "punctuation.terminator",
          "punctuation.definition.tag",
        ],
        settings: { foreground: palette.punctuation },
      },
      {
        scope: [
          "keyword",
          "storage",
          "storage.type",
          "storage.modifier",
          "keyword.control",
          "keyword.operator.new",
          "keyword.operator.expression",
          "keyword.operator.logical",
          "support.function.builtin.shell",
          "entity.name.tag",
          "markup.heading",
        ],
        settings: { foreground: palette.keyword },
      },
      {
        scope: [
          "string",
          "string.quoted",
          "string.template",
          "punctuation.definition.string",
          "markup.inline.raw",
          "string.unquoted.plain.out.yaml",
        ],
        settings: { foreground: palette.string },
      },
      {
        scope: [
          "constant",
          "constant.numeric",
          "constant.language",
          "constant.character.escape",
          "support.constant",
          "variable.language",
          "constant.other.option",
        ],
        settings: { foreground: palette.constant },
      },
      {
        scope: [
          "entity.name.function",
          "support.function",
          "meta.function-call entity.name.function",
          "entity.name.type",
          "entity.name.class",
          "support.type",
          "support.class",
          "entity.other.attribute-name",
          "support.type.property-name",
          "entity.name.tag.yaml",
          "meta.object-literal.key",
          "entity.name.command",
          "markup.underline.link",
        ],
        settings: { foreground: palette.entity },
      },
      {
        scope: ["variable", "variable.other", "variable.parameter", "meta.definition.variable"],
        settings: { foreground: palette.variable },
      },
      { scope: ["markup.bold"], settings: { fontStyle: "bold" } },
      { scope: ["markup.italic"], settings: { fontStyle: "italic" } },
      { scope: ["invalid", "invalid.illegal"], settings: { foreground: palette.invalid } },
    ],
  }
}

export const codeThemeLight = createCodeTheme("frpp-paper-light", "light", {
  foreground: "#292524",
  background: "#ffffff",
  comment: "#78716c",
  punctuation: "#78716c",
  keyword: "#1d4ed8",
  string: "#4d6b23",
  constant: "#9a5b13",
  entity: "#0f6e78",
  variable: "#1c1917",
  invalid: "#b42318",
})

export const codeThemeDark = createCodeTheme("frpp-paper-dark", "dark", {
  foreground: "#e7e5e4",
  background: "#22201e",
  comment: "#8b857f",
  punctuation: "#948e88",
  keyword: "#7cb3fc",
  string: "#9cc06e",
  constant: "#e0b25a",
  entity: "#6bc5cd",
  variable: "#fafaf9",
  invalid: "#f48c84",
})
