// alphahunter frontend ESLint v9 flat config
// v9 默认 flat config（替代 v8 .eslintrc.* legacy）
//
// 关键：plugin-vue 用 vue-eslint-parser 解析 .vue；tseslint 用 tseslint parser
// 解析 .ts/.tsx。两个 parser 不能在 .vue 上冲突 — typescript-eslint base 是
// files=ALL，会覆盖 .vue 的 vue parser。所以用 tseslint.config() helper 限制
// 范围到 .ts/.tsx/.vue <script lang="ts">，让 vue-eslint-parser 作为外层 parser。
//
// 范围：src/ + tests/
// 忽略：node_modules / dist / public（静态资源）

import js from '@eslint/js'
import pluginVue from 'eslint-plugin-vue'
import tseslint from 'typescript-eslint'

export default [
  // 忽略目录
  {
    ignores: [
      'node_modules/**',
      'dist/**',
      'public/**',
      '.worktrees/**',
      '*.config.js',
      '*.config.ts',
      'index.html',
    ],
  },

  // 基础 JS 推荐规则（全局）
  js.configs.recommended,

  // Vue flat/base：注册 vue 插件 + vue-eslint-parser for .vue
  ...pluginVue.configs['flat/base'],
  // Vue 3 推荐规则
  ...pluginVue.configs['flat/recommended'],

  // TypeScript: 把 tseslint recommended 展开到 .ts/.tsx
  // .vue 文件的 <script lang="ts"> 由 vue-eslint-parser 解析（下面 parserOptions.parser）
  ...tseslint.configs.recommended.map((c) => ({
    ...c,
    files: ['**/*.ts', '**/*.tsx'],
  })),

  // .ts / .tsx 显式 tseslint parser
  {
    files: ['**/*.ts', '**/*.tsx'],
    languageOptions: {
      parser: tseslint.parser,
      parserOptions: {
        ecmaVersion: 'latest',
        sourceType: 'module',
      },
    },
  },
  // .vue 文件的 <script lang="ts"> 解析：vue-eslint-parser 解析 SFC 结构，
  // tseslint parser 解析 <script> 内的 TS 代码
  {
    files: ['**/*.vue'],
    languageOptions: {
      parserOptions: {
        parser: tseslint.parser,
        extraFileExtensions: ['.vue'],
      },
    },
  },

  // 规则定制（避免太严格的 pre-existing 噪音）
  {
    plugins: {
      '@typescript-eslint': tseslint.plugin,
    },
    rules: {
      // Vue 3 + <script setup> 模式：多单词组件名可选
      'vue/multi-word-component-names': 'off',
      // TS: 允许 any 在 frontend 场景下偶尔出现
      '@typescript-eslint/no-explicit-any': 'off',
      // TS: 允许未使用变量（store destructure 经常出现）
      '@typescript-eslint/no-unused-vars': [
        'warn',
        { argsIgnorePattern: '^_', varsIgnorePattern: '^_' },
      ],
      // TS/Vue 脚本统一交给上面的类型感知规则，避免与 JS 基础规则重复报错
      'no-unused-vars': 'off',
      // 现有代码大量用 console 调试
      'no-console': 'off',
      // 空函数 (catch 块常见)
      'no-empty': ['error', { allowEmptyCatch: true }],
    },
  },
]
