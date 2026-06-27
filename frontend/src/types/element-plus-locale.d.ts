// element-plus 的 locale 子路径没有自带 .d.ts
// shim 一下，避免 vue-tsc 报 TS7016
declare module 'element-plus/dist/locale/*.mjs' {
  const locale: import('element-plus/es/locale').Language
  export default locale
}
