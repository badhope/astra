import { useCallback, useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { api } from '@/lib/api'

type FieldType = 'text' | 'number' | 'textarea' | 'boolean' | 'select' | 'password'

type SettingField = {
  key: string
  label: string
  hint?: string
  type?: FieldType
  rows?: number
  placeholder?: string
  options?: Array<{ value: string; label: string }>
  mono?: boolean
  /** 敏感字段只读取“是否已配置”的布尔标记，GET 不会返回明文 */
  configuredFlag?: string
}

type SettingCard = {
  id: string
  title: string
  desc?: string
  fields: SettingField[]
}

type SettingSection = {
  id: string
  label: string
  kicker: string
  title: string
  desc: string
  cards: SettingCard[]
}

const SITE_BASIC_FIELDS: SettingField[] = [
  { key: 'SystemName', label: '站点名称' },
  { key: 'ServerAddress', label: '站点地址', hint: '例如 https://astra.badhope.top' },
  { key: 'TopUpLink', label: '购买卡密链接', hint: '第三方发卡平台商品页地址' },
  { key: 'Logo', label: 'Logo 地址' },
  { key: 'Footer', label: '页脚文案（支持 HTML）', type: 'textarea', rows: 3 },
]

const CONTENT_FIELDS: SettingField[] = [
  { key: 'AstraWelcomeTitle', label: '首页欢迎标题', hint: '留空使用默认「有什么可以帮你的？」' },
  { key: 'AstraWelcomeDesc', label: '首页欢迎说明', type: 'textarea', rows: 2, hint: '留空使用默认说明' },
  { key: 'AstraAnnouncement', label: '对话页顶部短公告', hint: '显示在对话页顶部、可关闭；留空不显示', type: 'textarea', rows: 2 },
  { key: 'Notice', label: '全站通知（Notice，支持 Markdown）', type: 'textarea', rows: 6 },
  { key: 'AstraSeoTitle', label: '聊天页 SEO 标题', hint: '留空沿用站点默认标题' },
  { key: 'AstraSeoDesc', label: '聊天页 SEO 描述', type: 'textarea', rows: 2 },
  { key: 'AstraUpdateLog', label: '更新日志', hint: '侧栏「更新日志」弹窗展示，一行一条，可写版本号和更新说明', type: 'textarea', rows: 8 },
  { key: 'AstraHelpHtml', label: '帮助中心 / FAQ 自定义 HTML', hint: '留空使用内置帮助中心；填写后整页替换', type: 'textarea', rows: 10 },
]

const AUTH_FIELDS: SettingField[] = [
  { key: 'PasswordLoginEnabled', label: '密码登录', type: 'boolean', hint: '关闭前请确认至少有一种可用的第三方登录方式，避免管理员无法登录' },
  { key: 'PasswordRegisterEnabled', label: '密码注册', type: 'boolean', hint: '允许邮箱/用户名 + 密码注册，同时受下方总注册开关控制' },
  { key: 'RegisterEnabled', label: '开放注册', type: 'boolean', hint: '关闭后停止新用户注册（已有用户不受影响）' },
  { key: 'EmailVerificationEnabled', label: '注册邮箱验证', type: 'boolean', hint: '开启后注册需要邮箱验证码，请先在「邮件发送」配置可用邮箱' },
  { key: 'QuotaRemindEnabled', label: '余额不足提醒', type: 'boolean' },
  { key: 'QuotaRemindThreshold', label: '余额提醒阈值', type: 'number', hint: '与账户余额单位一致；默认 342465 约等于 ¥5' },
]

const SECURITY_FIELDS: SettingField[] = [
  { key: 'TurnstileCheckEnabled', label: 'Turnstile 人机验证', type: 'boolean', hint: '开启前需先填写 Site Key 与 Secret Key' },
  { key: 'TurnstileSiteKey', label: 'Turnstile Site Key' },
  { key: 'TurnstileSecretKey', label: 'Turnstile Secret Key', type: 'password', configuredFlag: 'TurnstileSecretKeyConfigured' },
  { key: 'EmailDomainRestrictionEnabled', label: '限制注册邮箱域名', type: 'boolean', hint: '开启前先填写下方白名单' },
  { key: 'EmailDomainWhitelist', label: '邮箱域名白名单', hint: '逗号分隔，例如 qq.com,163.com,gmail.com' },
  { key: 'EmailAliasRestrictionEnabled', label: '禁止邮箱别名重复注册', type: 'boolean', hint: '拦截 user+alias@ 等变体重复注册' },
]

const EMAIL_FIELDS: SettingField[] = [
  {
    key: 'EmailProvider',
    label: '邮件发送方式',
    type: 'select',
    options: [
      { value: 'smtp', label: 'SMTP（自建/邮箱服务商）' },
      { value: 'resend', label: 'Resend（API）' },
    ],
    hint: '切换后保存即可生效；请同时填写所选方式的参数',
  },
  { key: 'SMTPServer', label: 'SMTP 服务器', placeholder: 'smtp.example.com' },
  { key: 'SMTPPort', label: 'SMTP 端口', type: 'number', placeholder: '465 / 587 / 2525' },
  { key: 'SMTPAccount', label: 'SMTP 账号' },
  { key: 'SMTPToken', label: 'SMTP 密码 / 授权码', type: 'password', configuredFlag: 'SMTPTokenConfigured' },
  { key: 'SMTPFrom', label: '发件人地址', placeholder: 'noreply@example.com' },
  { key: 'SMTPSSLEnabled', label: 'SMTP SSL/TLS', type: 'boolean', hint: '通常 465 端口使用 SSL' },
  { key: 'SMTPStartTLSEnabled', label: 'SMTP STARTTLS', type: 'boolean', hint: '通常 587 端口使用 STARTTLS' },
  { key: 'SMTPForceAuthLogin', label: '强制 AUTH LOGIN', type: 'boolean', hint: '部分邮箱服务商需要开启' },
  { key: 'SMTPInsecureSkipVerify', label: '跳过 SMTP 证书校验', type: 'boolean', hint: '仅排障时临时开启，生产建议关闭' },
  { key: 'ResendApiKey', label: 'Resend API Key', type: 'password', configuredFlag: 'ResendKeyConfigured' },
  { key: 'ResendFrom', label: 'Resend 发件人', placeholder: 'Astra <noreply@example.com>' },
]

const GITHUB_FIELDS: SettingField[] = [
  { key: 'GitHubOAuthEnabled', label: '启用 GitHub 登录', type: 'boolean' },
  { key: 'GitHubClientId', label: 'GitHub Client ID', mono: true },
  { key: 'GitHubClientSecret', label: 'GitHub Client Secret', type: 'password', configuredFlag: 'GitHubClientSecretConfigured' },
]

const OIDC_FIELDS: SettingField[] = [
  { key: 'oidc.enabled', label: '启用 OIDC 登录', type: 'boolean' },
  { key: 'oidc.display_name', label: '显示名称', placeholder: '例如 企业 SSO' },
  { key: 'oidc.client_id', label: 'Client ID', mono: true },
  { key: 'oidc.client_secret', label: 'Client Secret', type: 'password', configuredFlag: 'oidc.client_secret_configured' },
  { key: 'oidc.well_known', label: 'Well-Known 地址', hint: '填写后可自动获取端点；也可手填下方端点', mono: true },
  { key: 'oidc.authorization_endpoint', label: 'Authorization Endpoint', mono: true },
  { key: 'oidc.token_endpoint', label: 'Token Endpoint', mono: true },
  { key: 'oidc.user_info_endpoint', label: 'UserInfo Endpoint', mono: true },
]

const DISCORD_FIELDS: SettingField[] = [
  { key: 'discord.enabled', label: '启用 Discord 登录', type: 'boolean' },
  { key: 'discord.client_id', label: 'Client ID', mono: true },
  { key: 'discord.client_secret', label: 'Client Secret', type: 'password', configuredFlag: 'discord.client_secret_configured' },
]

const SAML_FIELDS: SettingField[] = [
  { key: 'saml.enabled', label: '启用 SAML SSO', type: 'boolean', hint: '开启前请完整填写 IdP 元数据与证书' },
  { key: 'saml.display_name', label: '显示名称', placeholder: '例如 企业 SSO' },
  { key: 'saml.idp_entity_id', label: 'IdP Entity ID', mono: true },
  { key: 'saml.idp_sso_url', label: 'IdP SSO URL', mono: true, placeholder: 'https://idp.example.com/sso/saml' },
  { key: 'saml.idp_certificate', label: 'IdP 签名证书', type: 'textarea', rows: 5, mono: true, placeholder: '-----BEGIN CERTIFICATE-----' },
  { key: 'saml.sp_entity_id', label: 'SP Entity ID', mono: true, hint: '留空默认使用 站点地址 + /api/oauth/saml/metadata' },
  { key: 'saml.auto_create', label: '首次登录自动创建账号', type: 'boolean' },
  { key: 'saml.allowed_email_domains', label: '允许的邮箱域名', hint: '逗号或空格分隔；留空不限制' },
  { key: 'saml.attribute_email', label: '邮箱属性名', placeholder: 'email' },
  { key: 'saml.attribute_display_name', label: '显示名属性名', placeholder: 'displayName' },
  { key: 'saml.attribute_username', label: '用户名属性名', placeholder: 'username' },
]

const LDAP_FIELDS: SettingField[] = [
  { key: 'ldap.enabled', label: '启用 LDAP / AD 目录登录', type: 'boolean', hint: '开启前请完整填写服务器、Base DN 与用户过滤器；密码只用于向目录验证，不会保存' },
  { key: 'ldap.display_name', label: '显示名称', placeholder: '例如 企业目录' },
  { key: 'ldap.server_url', label: '目录服务器地址', mono: true, placeholder: 'ldaps://ldap.example.com:636' },
  { key: 'ldap.bind_dn', label: '绑定 DN', mono: true, placeholder: 'cn=svc-astra,ou=services,dc=example,dc=com' },
  { key: 'ldap.bind_password', label: '绑定密码', type: 'password' },
  { key: 'ldap.base_dn', label: 'Base DN', mono: true, placeholder: 'ou=people,dc=example,dc=com' },
  { key: 'ldap.user_filter', label: '用户过滤器', mono: true, placeholder: '(uid={{username}})', hint: '必须包含 {{username}} 占位符，登录时会自动转义' },
  { key: 'ldap.username_attribute', label: '用户名属性', placeholder: 'uid' },
  { key: 'ldap.email_attribute', label: '邮箱属性', placeholder: 'mail' },
  { key: 'ldap.display_name_attribute', label: '显示名属性', placeholder: 'cn' },
  { key: 'ldap.group_attribute', label: '用户组属性', placeholder: 'memberOf' },
  { key: 'ldap.admin_groups', label: '管理员组', hint: '逗号分隔的组 DN 或 CN；命中后登录用户角色同步为管理员' },
  { key: 'ldap.default_group', label: '默认分组', placeholder: 'default' },
  { key: 'ldap.allowed_email_domains', label: '允许的邮箱域名', hint: '逗号或空格分隔；留空不限制' },
  { key: 'ldap.auto_create', label: '首次登录自动创建账号', type: 'boolean' },
  { key: 'ldap.auto_update', label: '登录时同步显示名 / 邮箱 / 角色 / 分组', type: 'boolean' },
]

const LIMIT_FIELDS: SettingField[] = [
  { key: 'ModelRequestRateLimitEnabled', label: '启用模型请求限流', type: 'boolean' },
  { key: 'ModelRequestRateLimitCount', label: '失败请求上限', type: 'number', hint: '窗口内达到该失败次数后触发限流' },
  { key: 'ModelRequestRateLimitSuccessCount', label: '成功请求上限', type: 'number', hint: '窗口内达到该成功次数后触发限流' },
  { key: 'ModelRequestRateLimitDurationMinutes', label: '限流窗口（分钟）', type: 'number' },
  { key: 'FreeModelDailyLimitEnabled', label: '启用免费模型每日额度', type: 'boolean' },
  { key: 'FreeModelUserDailyLimit', label: '单用户单模型每日免费次数', type: 'number', hint: '管理员不受此限制' },
  { key: 'FreeModelUserTotalDailyLimit', label: '单用户每日免费总次数', type: 'number' },
  { key: 'FreeModelSiteDailyLimit', label: '全站单模型每日免费次数', type: 'number' },
  { key: 'RetryTimes', label: '上游失败重试次数', type: 'number' },
  { key: 'ChannelDisableThreshold', label: '渠道自动禁用阈值（秒）', type: 'number', hint: '请求超过该耗时会计入渠道健康统计' },
  { key: 'AutomaticDisableChannelEnabled', label: '自动禁用异常渠道', type: 'boolean' },
  { key: 'AutomaticEnableChannelEnabled', label: '自动恢复可用渠道', type: 'boolean' },
]

const PAYMENT_FIELDS: SettingField[] = [
  { key: 'PayAddress', label: '易支付网关地址', hint: '例如 https://pay.example.com，填写后需同时填写商户 PID、密钥和支付方式' },
  { key: 'EpayId', label: '商户 PID（EpayId）', hint: '易支付商户后台获取' },
  { key: 'EpayKey', label: '商户密钥（EpayKey）', type: 'password', configuredFlag: 'EpayKeyConfigured', hint: 'MD5 签名必填；RSA 签名留空并填写下方密钥' },
  {
    key: 'payment_setting.epay_sign_type',
    label: '签名方式',
    type: 'select',
    options: [
      { value: 'MD5', label: 'MD5' },
      { value: 'RSA', label: 'RSA' },
    ],
    hint: '默认 MD5',
  },
  { key: 'payment_setting.epay_merchant_private_key', label: 'RSA 商户私钥', type: 'password', rows: 3, mono: true, configuredFlag: 'payment_setting.epay_merchant_private_key_configured', hint: '仅 RSA 签名需要；多行内容会完整提交' },
  { key: 'payment_setting.epay_platform_public_key', label: 'RSA 平台公钥', type: 'textarea', rows: 3, mono: true, hint: '仅 RSA 签名需要' },
  { key: 'PayMethods', label: '支付方式 JSON', type: 'textarea', rows: 4, mono: true, hint: '示例：[{"name":"支付宝","type":"alipay","color":"#1677FF"},{"name":"微信支付","type":"wxpay","color":"#07C160"}]；留空或 [] 不开启在线充值' },
  { key: 'payment_setting.amount_options', label: '金额预设 JSON', type: 'textarea', rows: 2, mono: true, hint: '例如 [10,20,50,100,200,500]，留空使用默认档位' },
  { key: 'payment_setting.amount_discount', label: '金额折扣 JSON', type: 'textarea', rows: 2, mono: true, hint: '可选，例如 {"100":0.95}；不配置则无折扣' },
]

const SETTINGS_SECTIONS: SettingSection[] = [
  {
    id: 'site',
    label: '站点与文案',
    kicker: 'SITE',
    title: '站点基础与公开文案',
    desc: '站点信息、首页欢迎语、公告、SEO、更新日志与帮助中心都在这里维护，保存后立即生效。',
    cards: [
      { id: 'basic', title: '站点基础设置', fields: SITE_BASIC_FIELDS },
      { id: 'content', title: '文案与公告', desc: '首页欢迎语、对话页公告、全站通知、SEO、更新日志和帮助中心都能在这里直接改。', fields: CONTENT_FIELDS },
    ],
  },
  {
    id: 'auth',
    label: '登录与安全',
    kicker: 'AUTH',
    title: '登录、注册与账户安全',
    desc: '控制密码登录注册、邮箱验证、余额提醒以及人机验证与注册邮箱限制。关闭登录方式前，请先确认其它登录入口可用。',
    cards: [
      { id: 'login', title: '登录与注册', fields: AUTH_FIELDS },
      { id: 'security', title: '人机验证与邮箱限制', fields: SECURITY_FIELDS },
    ],
  },
  {
    id: 'email',
    label: '邮件发送',
    kicker: 'MAIL',
    title: '邮件发送配置',
    desc: '用于注册验证码、找回密码和账户安全通知。SMTP 与 Resend 二选一；密钥类字段不显示明文，留空表示不修改。',
    cards: [{ id: 'email', title: 'SMTP / Resend', fields: EMAIL_FIELDS }],
  },
  {
    id: 'oauth',
    label: '第三方登录',
    kicker: 'OAUTH',
    title: 'GitHub / OIDC / Discord 登录',
    desc: '配置第三方账号登录。回调地址分别为 站点地址 + /oauth/github、/oauth/oidc、/oauth/discord；Client Secret 留空表示不修改。',
    cards: [
      { id: 'github', title: 'GitHub OAuth', fields: GITHUB_FIELDS },
      { id: 'oidc', title: 'OIDC 单点登录', fields: OIDC_FIELDS },
      { id: 'discord', title: 'Discord OAuth', fields: DISCORD_FIELDS },
    ],
  },
  {
    id: 'sso',
    label: '企业 SSO',
    kicker: 'SAML / LDAP',
    title: 'SAML 2.0 与 LDAP 企业目录登录',
    desc: 'SAML 以 Astra 作为 Service Provider 接入企业 IdP；LDAP/AD 使用目录账号密码直连登录，支持自动开通与登录时同步资料/角色。',
    cards: [
      { id: 'saml', title: 'SAML IdP 配置', fields: SAML_FIELDS },
      { id: 'ldap', title: 'LDAP / Active Directory 目录登录', fields: LDAP_FIELDS },
    ],
  },
  {
    id: 'limits',
    label: '额度与限流',
    kicker: 'LIMITS',
    title: '请求限流与免费额度',
    desc: '控制模型请求限流、免费模型每日额度和上游失败重试/渠道自动禁用策略。管理员默认豁免免费模型与个人配额限制。',
    cards: [{ id: 'limits', title: '限流与防护策略', fields: LIMIT_FIELDS }],
  },
  {
    id: 'payment',
    label: '在线支付',
    kicker: 'PAYMENT',
    title: '在线支付（易支付兼容网关）',
    desc: '配置完成后钱包页会自动出现「在线充值」，支持支付宝 / 微信等通道；不配置时继续使用卡密充值。回调地址为 站点地址 + /api/user/epay/notify。',
    cards: [{ id: 'payment', title: '易支付与金额档位', fields: PAYMENT_FIELDS }],
  },
]

const ALL_FIELDS = SETTINGS_SECTIONS.flatMap((section) => section.cards.flatMap((card) => card.fields))

function unwrap(res: any) {
  const body = res?.data ?? res
  return body?.data ?? body
}

function bodyOf(res: any) {
  return res?.data ?? res
}

function errMsg(e: any): string {
  return (
    e?.response?.data?.message ||
    e?.response?.data?.message_key ||
    e?.message ||
    '请求失败'
  )
}

function isSwitchField(field: SettingField) {
  return field.type === 'boolean'
}

function configuredPlaceholder(field: SettingField, configured: Record<string, boolean>) {
  const flag = field.configuredFlag || `${field.key}Configured`
  return configured[flag] ? '已配置，留空表示不修改' : '未配置，输入后保存'
}

export function SettingsTab(props: { canEdit: boolean }) {
  const [values, setValues] = useState<Record<string, string>>({})
  const [original, setOriginal] = useState<Record<string, string>>({})
  const [configured, setConfigured] = useState<Record<string, boolean>>({})
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [activeSection, setActiveSection] = useState('site')

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.get('/api/option/')
      const list = unwrap(res)
      const map: Record<string, string> = {}
      if (Array.isArray(list)) {
        for (const item of list) {
          if (item && typeof item.key === 'string') map[item.key] = String(item.value ?? '')
        }
      }
      const next: Record<string, string> = {}
      const flags: Record<string, boolean> = {}
      for (const f of ALL_FIELDS) {
        if (f.type === 'password') {
          next[f.key] = ''
          const flag = f.configuredFlag || `${f.key}Configured`
          flags[flag] = map[flag] === 'true'
        } else {
          next[f.key] = map[f.key] ?? ''
        }
      }
      setValues(next)
      setOriginal({ ...next })
      setConfigured(flags)
    } catch (e) {
      toast.error(`读取设置失败：${  errMsg(e)}`)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    if (props.canEdit) void load()
    else setLoading(false)
  }, [load, props.canEdit])

  const changedFields = useMemo(() => {
    return ALL_FIELDS.filter((f) => {
      if (f.type === 'password') return (values[f.key] ?? '').trim() !== ''
      return (values[f.key] ?? '') !== (original[f.key] ?? '')
    })
  }, [values, original])

  const dirtySections = useMemo(() => {
    const set = new Set<string>()
    for (const field of changedFields) {
      const section = SETTINGS_SECTIONS.find((item) => item.cards.some((card) => card.fields.some((f) => f.key === field.key)))
      if (section) set.add(section.id)
    }
    return set
  }, [changedFields])

  const reset = () => {
    if (changedFields.length === 0) {
      toast.info('没有未保存的改动')
      return
    }
    setValues({ ...original })
    toast.info('已撤销未保存的改动')
  }

  const save = async () => {
    if (changedFields.length === 0) {
      toast.info('没有改动')
      return
    }
    setSaving(true)
    // 先保存普通字段，最后保存 Enabled 开关，确保“填完 Client ID 再开启 OAuth”同一次保存也能通过校验。
    const ordered = [...changedFields].sort((a, b) => {
      const aSwitch = /(^|\.)(enabled|Enabled)$/.test(a.key) || isSwitchField(a)
      const bSwitch = /(^|\.)(enabled|Enabled)$/.test(b.key) || isSwitchField(b)
      return Number(aSwitch) - Number(bSwitch)
    })
    const saved: SettingField[] = []
    try {
      for (const f of ordered) {
        const res = await api.put('/api/option/', {
          key: f.key,
          value: values[f.key] ?? '',
        })
        const body = bodyOf(res)
        if (body?.success === false) throw new Error(body.message || '保存失败')
        saved.push(f)
      }
      toast.success(`已保存 ${saved.length} 项设置`)
    } catch (e) {
      toast.error(`保存失败${saved.length ? `（已保存 ${saved.length} 项）` : ''}：${  errMsg(e)}`)
    } finally {
      setSaving(false)
      if (saved.length > 0) {
        setValues((prev) => {
          const next = { ...prev }
          for (const f of saved) {
            if (f.type === 'password') next[f.key] = ''
          }
          return next
        })
        setOriginal((prev) => {
          const next = { ...prev }
          for (const f of saved) {
            next[f.key] = f.type === 'password' ? '' : (values[f.key] ?? '')
          }
          return next
        })
        setConfigured((prev) => {
          const next = { ...prev }
          for (const f of saved) {
            if (f.type === 'password' && (values[f.key] ?? '').trim() !== '') {
              next[f.configuredFlag || `${f.key}Configured`] = true
            }
          }
          return next
        })
      }
    }
  }

  if (!props.canEdit) {
    return (
      <div className='text-muted-foreground py-16 text-center text-sm'>
        站点设置仅超级管理员可编辑。
      </div>
    )
  }

  const active = SETTINGS_SECTIONS.find((item) => item.id === activeSection) ?? SETTINGS_SECTIONS[0]

  return (
    <div className='space-y-3'>
      <Card className='gap-0 overflow-hidden py-0'>
        <div className='flex flex-wrap items-start justify-between gap-3 border-b px-4 py-3.5 sm:px-5'>
          <div className='min-w-0'>
            <div className='text-sm font-semibold'>系统配置中心</div>
            <div className='text-muted-foreground mt-0.5 text-xs leading-5'>
              站点、登录安全、邮件、第三方登录、企业 SSO、额度限流与支付统一在这里维护；保存后立即生效。密钥类字段只显示「已配置 / 未配置」，留空表示不修改。
            </div>
          </div>
          <div className='flex shrink-0 items-center gap-2'>
            <Button size='sm' variant='outline' disabled={saving || loading || changedFields.length === 0} onClick={reset}>
              撤销改动
            </Button>
            <Button size='sm' disabled={saving || loading || changedFields.length === 0} onClick={() => void save()}>
              {saving ? '保存中…' : changedFields.length > 0 ? `保存修改（${changedFields.length}）` : '保存修改'}
            </Button>
          </div>
        </div>
        <div className='flex flex-wrap gap-1.5 p-3 sm:px-5'>
          {SETTINGS_SECTIONS.map((section) => {
            const on = section.id === active.id
            const dirty = dirtySections.has(section.id)
            return (
              <button
                key={section.id}
                type='button'
                onClick={() => setActiveSection(section.id)}
                className={`inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-medium transition-colors ${
                  on
                    ? 'bg-foreground text-background'
                    : 'text-muted-foreground hover:bg-muted hover:text-foreground'
                }`}
              >
                {section.label}
                {dirty ? <span className={`size-1.5 rounded-full ${on ? 'bg-background' : 'bg-amber-500'}`} aria-label='有未保存改动' /> : null}
              </button>
            )
          })}
        </div>
      </Card>

      {loading ? (
        <Card className='gap-0 overflow-hidden py-0'>
          <div className='text-muted-foreground px-5 py-14 text-center text-sm'>加载配置中…</div>
        </Card>
      ) : (
        <div className='space-y-3'>
          <div className='px-1'>
            <div className='text-base font-semibold'>{active.title}</div>
            <div className='text-muted-foreground mt-1 text-xs leading-5'>{active.desc}</div>
          </div>
          {active.cards.map((card) => (
            <Card key={card.id} className='gap-0 overflow-hidden py-0'>
              <div className='border-b px-4 py-3 sm:px-5'>
                <div className='text-sm font-semibold'>{card.title}</div>
                {card.desc ? <div className='text-muted-foreground mt-0.5 text-xs leading-5'>{card.desc}</div> : null}
              </div>
              <div className='divide-y divide-border/50'>
                {card.fields.map((field) => (
                  <SettingFieldRow
                    key={field.key}
                    field={field}
                    value={values[field.key] ?? ''}
                    configured={configured}
                    onChange={(value) => setValues((prev) => ({ ...prev, [field.key]: value }))}
                  />
                ))}
              </div>
            </Card>
          ))}
        </div>
      )}
    </div>
  )
}

function SettingFieldRow({
  field,
  value,
  configured,
  onChange,
}: {
  field: SettingField
  value: string
  configured: Record<string, boolean>
  onChange: (value: string) => void
}) {
  const type = field.type ?? 'text'
  const flag = field.configuredFlag || `${field.key}Configured`
  const isConfigured = type === 'password' && Boolean(configured[flag])

  if (type === 'boolean') {
    return (
      <div className='flex items-start justify-between gap-4 px-4 py-3 sm:px-5'>
        <div className='min-w-0'>
          <div className='text-xs font-medium'>{field.label}</div>
          {field.hint ? <div className='text-muted-foreground mt-0.5 text-[11px] leading-5'>{field.hint}</div> : null}
        </div>
        <Switch
          checked={value === 'true'}
          onCheckedChange={(checked) => onChange(checked ? 'true' : 'false')}
          aria-label={field.label}
        />
      </div>
    )
  }

  return (
    <div className='px-4 py-3 sm:px-5'>
      <label className='mb-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs font-medium'>
        <span>{field.label}</span>
        {type === 'password' ? (
          <span
            className={`rounded-full px-1.5 py-0.5 text-[10px] font-normal ${
              isConfigured ? 'bg-emerald-500/10 text-emerald-700' : 'bg-muted text-muted-foreground'
            }`}
          >
            {isConfigured ? '已配置' : '未配置'}
          </span>
        ) : null}
        {field.hint ? <span className='text-muted-foreground font-normal'>{field.hint}</span> : null}
      </label>
      {type === 'select' ? (
        <select
          value={value}
          onChange={(e) => onChange(e.target.value)}
          aria-label={field.label}
          className='bg-background h-9 w-full rounded-md border px-3 text-sm outline-none focus:border-primary/50 sm:max-w-md'
        >
          {(field.options || []).map((option) => (
            <option key={option.value} value={option.value}>
              {option.label}
            </option>
          ))}
        </select>
      ) : type === 'textarea' ? (
        <textarea
          value={value}
          onChange={(e) => onChange(e.target.value)}
          rows={field.rows ?? 3}
          placeholder={field.placeholder}
          className={`bg-background w-full rounded-md border px-3 py-2 text-sm leading-relaxed ${field.mono ? 'font-mono text-xs' : ''}`}
        />
      ) : type === 'password' && field.rows ? (
        <textarea
          value={value}
          onChange={(e) => onChange(e.target.value)}
          rows={field.rows}
          placeholder={configuredPlaceholder(field, configured)}
          autoComplete='new-password'
          className={`bg-background w-full rounded-md border px-3 py-2 font-mono text-xs leading-relaxed ${isConfigured ? 'placeholder:text-muted-foreground' : ''}`}
        />
      ) : (
        <Input
          type={type === 'password' ? 'password' : type === 'number' ? 'number' : 'text'}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={type === 'password' ? configuredPlaceholder(field, configured) : field.placeholder}
          autoComplete={type === 'password' ? 'new-password' : undefined}
          className={`h-9 ${field.mono || type === 'password' ? 'font-mono text-xs' : ''} sm:max-w-xl`}
        />
      )}
    </div>
  )
}