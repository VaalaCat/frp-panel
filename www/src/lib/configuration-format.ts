import type { Plugin } from "prettier"

export type ConfigTextFormat = "toml" | "json" | "yaml"

export async function formatConfigurationText(
  text: string,
  format: ConfigTextFormat
): Promise<string> {
  const bom = text.startsWith("\uFEFF") ? "\uFEFF" : ""
  const source = bom ? text.slice(1) : text
  let plugins: Plugin[]
  switch (format) {
    case "json":
      // JSON 原文必须符合严格语法；打印语法树以保留大整数的字面值。
      JSON.parse(source)
      plugins = await Promise.all([
        import("prettier/plugins/babel"),
        import("prettier/plugins/estree"),
      ])
      break
    case "toml":
      plugins = [await import("prettier-plugin-toml")]
      break
    case "yaml":
      plugins = [await import("prettier/plugins/yaml")]
      break
    default:
      throw new Error("Unsupported configuration format")
  }
  const { format: print } = await import("prettier/standalone")
  const formatted = await print(source, {
    parser: format,
    plugins,
    tabWidth: 2,
    printWidth: 80,
    endOfLine: "lf",
  })
  return bom + (format === "json" ? formatted.trimEnd() : formatted)
}
