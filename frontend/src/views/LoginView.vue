<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'

import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const router = useRouter()
const route = useRoute()

// mode: 'login' or 'signup' (toggle via tab)
const mode = ref<'login' | 'signup'>('login')

const username = ref('')
const email = ref('')
const password = ref('')
const passwordConfirm = ref('')
const submitting = ref(false)

// 表单校验（Element Plus async-validator 约定：cb() 收 string = error，undefined = success）
const usernameRule = (val: string): string | undefined => {
  if (!val) return '用户名必填'
  if (val.length < 3) return '至少 3 个字符'
  if (val.length > 32) return '最多 32 个字符'
  if (!/^[a-zA-Z0-9_]+$/.test(val)) return '只允许字母 / 数字 / 下划线'
  return undefined
}

const passwordRule = (val: string): string | undefined => {
  if (!val) return '密码必填'
  if (val.length < 8) return '至少 8 个字符'
  return undefined
}

const passwordConfirmRule = (val: string): string | undefined => {
  if (val !== password.value) return '两次密码不一致'
  return undefined
}

const emailRule = (val: string): string | undefined => {
  if (!val) return undefined // 选填
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(val)) return '邮箱格式不对'
  return undefined
}

async function submit() {
  if (submitting.value) return
  submitting.value = true
  try {
    if (mode.value === 'login') {
      await auth.login(username.value.trim(), password.value)
      ElMessage.success('登录成功')
    } else {
      await auth.signup(username.value.trim(), password.value, email.value.trim() || undefined)
      ElMessage.success('注册成功')
    }
    // 跳回登录前页面（如果是从 protected 跳过来的）
    const redirect = (route.query.redirect as string) || '/'
    await router.push(redirect)
  } catch (e) {
    // 错误信息已由 http.ts interceptor 弹 ElMessage
    // 静默吞即可
    void e
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div class="login-page">
    <div class="login-card">
      <div class="brand">
        <div class="brand-mark">α</div>
        <h1 class="brand-text">alphahunter</h1>
        <p class="brand-sub">个人量化研究 · 投研辅助</p>
      </div>

      <el-tabs v-model="mode" class="tabs" :stretch="true">
        <el-tab-pane label="登录" name="login" />
        <el-tab-pane label="注册" name="signup" />
      </el-tabs>

      <el-form @submit.prevent="submit" label-position="top" class="form">
        <el-form-item label="用户名" :rules="[{ validator: (_r, v, cb) => cb(usernameRule(v) as string) }]">
          <el-input
            v-model="username"
            placeholder="字母 / 数字 / 下划线，3-32 字符"
            autocomplete="username"
            clearable
            data-test="login-username"
          />
        </el-form-item>

        <el-form-item
          v-if="mode === 'signup'"
          label="邮箱（选填）"
          :rules="[{ validator: (_r, v, cb) => cb(emailRule(v) as string) }]"
        >
          <el-input
            v-model="email"
            type="email"
            placeholder="用于找回密码（开发期可空）"
            autocomplete="email"
            clearable
            data-test="login-email"
          />
        </el-form-item>

        <el-form-item label="密码" :rules="[{ validator: (_r, v, cb) => cb(passwordRule(v) as string) }]">
          <el-input
            v-model="password"
            type="password"
            show-password
            placeholder="至少 8 个字符"
            autocomplete="current-password"
            data-test="login-password"
          />
        </el-form-item>

        <el-form-item
          v-if="mode === 'signup'"
          label="确认密码"
          :rules="[{ validator: (_r, v, cb) => cb(passwordConfirmRule(v) as string) }]"
        >
          <el-input
            v-model="passwordConfirm"
            type="password"
            show-password
            placeholder="再输入一次"
            autocomplete="new-password"
            data-test="login-password-confirm"
          />
        </el-form-item>

        <el-button
          type="primary"
          :loading="submitting"
          native-type="submit"
          class="submit"
          data-test="login-submit"
          @click="submit"
        >
          {{ mode === 'login' ? '登录' : '注册' }}
        </el-button>
      </el-form>

      <p class="hint">
        dev 默认无用户 → 先用「注册」建账号，密码 ≥ 8 字符。
        数据存在本地 MySQL 8 容器 <code>mysql8_dev</code> / <code>alphahunter</code> 库。
      </p>
    </div>
  </div>
</template>

<style scoped>
.login-page {
  min-height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  background: radial-gradient(circle at 50% 0%, var(--brand-teal-soft, var(--brand-soft)), transparent 42%), var(--bg-primary);
  padding: var(--space-6);
}

.login-card {
  width: 100%;
  max-width: 420px;
  background: var(--surface-panel, var(--bg-secondary));
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-lg);
  padding: var(--space-8);
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}

.brand {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--space-2);
  margin-bottom: var(--space-2);
}
.brand-mark {
  width: 48px;
  height: 48px;
  border-radius: var(--radius-md);
  background: linear-gradient(145deg, var(--brand-teal, var(--brand)) 0%, var(--brand-strong) 100%);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 24px;
  font-weight: 700;
  color: white;
}
.brand-text {
  margin: 0;
  font-size: var(--font-2xl);
  font-weight: 600;
  color: var(--text-primary);
  letter-spacing: 0.3px;
}
.brand-sub {
  margin: 0;
  font-size: var(--font-sm);
  color: var(--text-secondary);
}

.tabs {
  margin-bottom: calc(-1 * var(--space-3));
}

.form {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}

.submit {
  width: 100%;
  margin-top: var(--space-3);
}

.hint {
  margin: 0;
  padding: var(--space-3);
  background: var(--bg-tertiary);
  border: 1px solid var(--border-secondary);
  border-radius: var(--radius-sm);
  font-size: var(--font-xs);
  color: var(--text-secondary);
  line-height: 1.6;
}
.hint code {
  font-family: var(--font-mono);
  background: var(--bg-elevated);
  padding: 1px 4px;
  border-radius: 3px;
  color: var(--text-primary);
  font-size: var(--font-xs);
}
</style>
