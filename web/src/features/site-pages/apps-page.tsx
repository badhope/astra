import { Link } from '@tanstack/react-router'
import {
  ArrowLeft,
  ArrowRight,
  Check,
  Copy,
  ExternalLink,
  KeyRound,
  Laptop,
  Layers,
  Plug,
  Terminal,
} from 'lucide-react'
import { useState, type ReactNode } from 'react'

import { PublicLayout } from '@/components/layout'
import { PageTransition } from '@/components/page-transition'

import { AppsToolDirectory, TOOL_DIRECTORY_CSS } from './apps-tool-directory'

const API_ORIGIN = 'https://astra.badhope.top'
const BASE_V1 = `${API_ORIGIN}/v1`
const CHAT_URL = `${BASE_V1}/chat/completions`

const CODEX_CONFIG = `model = "gpt-6.3-astra-A6"
model_provider = "astra"

[model_providers.astra]
name = "Astra"
base_url = "https://astra.badhope.top/v1"
env_key = "ASTRA_API_KEY"
wire_api = "responses"
requires_openai_auth = false`

const CODEX_ENV_MAC = `echo 'export ASTRA_API_KEY="sk-你的密钥"' >> ~/.zshrc
source ~/.zshrc
codex logout   # 之前登录过 ChatGPT 时执行
codex`

const CODEX_ENV_WIN = `$env:ASTRA_API_KEY = "sk-你的密钥"
setx ASTRA_API_KEY "sk-你的密钥"   # 写入用户环境变量，重开终端生效`

const CLAUDE_ENV = `export ANTHROPIC_BASE_URL="https://astra.badhope.top"
export ANTHROPIC_AUTH_TOKEN="sk-你的密钥"
export ANTHROPIC_MODEL="claude-sonnet-5-5-CO"
export ANTHROPIC_DEFAULT_SONNET_MODEL="claude-sonnet-5-5-CO"
export ANTHROPIC_DEFAULT_OPUS_MODEL="claude-opus-5-5-CO"
export ANTHROPIC_DEFAULT_HAIKU_MODEL="claude-haiku-5-5-CO"`

const NAV = [
  { id: 'tool-directory', label: '全部工具', meta: '80+ 客户端 / 平台' },
  { id: 'workbuddy', label: 'WorkBuddy', meta: 'OpenAI Chat' },
  { id: 'zcode', label: 'ZCode', meta: 'Anthropic / OpenAI' },
  { id: 'codex', label: 'Codex', meta: 'Responses' },
  { id: 'ccswitch', label: 'CC Switch', meta: '一键导入' },
  { id: 'claude-code', label: 'Claude Code', meta: 'Anthropic' },
  { id: 'protocols', label: '参数速查', meta: 'Base URL' },
]

function fallbackCopy(text: string) {
  try {
    const el = document.createElement('textarea')
    el.value = text
    el.setAttribute('readonly', '')
    el.style.position = 'fixed'
    el.style.opacity = '0'
    document.body.appendChild(el)
    el.select()
    document.execCommand('copy')
    document.body.removeChild(el)
  } catch {
    /* ignore */
  }
}

function CopyButton(props: { value: string }) {
  const [copied, setCopied] = useState(false)
  const onCopy = () => {
    const done = () => {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1500)
    }
    if (navigator.clipboard?.writeText) {
      navigator.clipboard.writeText(props.value).then(done).catch(() => {
        fallbackCopy(props.value)
        done()
      })
    } else {
      fallbackCopy(props.value)
      done()
    }
  }
  return (
    <button type='button' className='xjapps-copy' onClick={onCopy} aria-label='复制'>
      {copied ? <Check className='h-3.5 w-3.5' /> : <Copy className='h-3.5 w-3.5' />}
      <span>{copied ? '已复制' : '复制'}</span>
    </button>
  )
}

function ConfigRow(props: { label: string; value: string; hint?: string; copy?: boolean; mono?: boolean }) {
  const { label, value, hint, copy = true, mono = true } = props
  return (
    <div className='xjapps-row'>
      <span className='xjapps-row-label'>{label}</span>
      <div className='xjapps-row-body'>
        <div className='xjapps-row-value'>
          {mono ? <code>{value}</code> : <span>{value}</span>}
          {copy ? <CopyButton value={value} /> : null}
        </div>
        {hint ? <p>{hint}</p> : null}
      </div>
    </div>
  )
}

function CodeBlock(props: { title: string; code: string }) {
  return (
    <div className='xjapps-code'>
      <div className='xjapps-code-head'>
        <span>{props.title}</span>
        <CopyButton value={props.code} />
      </div>
      <pre>
        <code>{props.code}</code>
      </pre>
    </div>
  )
}

function PanelHead(props: { icon: ReactNode; title: string; desc: string; badge: string }) {
  return (
    <div className='xjapps-panel-head'>
      <div className='xjapps-panel-title'>
        <span className='xjapps-icon'>{props.icon}</span>
        <div>
          <h2>{props.title}</h2>
          <p>{props.desc}</p>
        </div>
      </div>
      <span className='xjapps-badge'>{props.badge}</span>
    </div>
  )
}

export function AppsPage() {
  return (
    <PublicLayout showMainContainer={false}>
      <PageTransition className='cosmic-card cosmic-doc-sheet mx-auto mt-2 w-full max-w-[1200px] px-4 pb-10 pt-20 sm:mt-6 sm:px-7 sm:pt-11 lg:px-9'>
        <style>{APPS_CSS + TOOL_DIRECTORY_CSS}</style>
        <div className='xjapps'>
          <header className='xjapps-header'>
            <div className='min-w-0 flex-1'>
              <div className='xjapps-eyebrow'>
                <span>ASTRA DOCS</span>
                <span className='xjapps-dot' />
                <span>CLIENTS & TOOLS</span>
              </div>
              <h1>客户端与接入工具</h1>
              <p className='xjapps-sub'>
                把 WorkBuddy、ZCode、Codex、Claude Code，以及 Cherry Studio、Chatbox、Cursor、Cline、Dify、Postman 等 80+ 主流国内外工具接到Astra。应用共用同一个 API Key 和余额，模型名和协议别填错即可；目录可直接搜索、按类别筛选。
              </p>
            </div>
            <Link to='/' className='xjapps-back'>
              <ArrowLeft className='h-4 w-4' />
              返回首页
            </Link>
          </header>

          <section className='xjapps-hero'>
            <div className='xjapps-hero-copy'>
              <span className='xjapps-kicker'>先拿通用参数</span>
              <h2>三步接进任何主流客户端与平台</h2>
              <p>
                先在接入中心创建 Key，再按应用选择协议和地址。支持自定义 OpenAI 兼容地址的客户端可直接使用同一 Base URL；模型名必须从模型广场完整复制，带后缀的 ID 不能省略。
              </p>
              <div className='xjapps-actions'>
                <Link to='/developer/keys' className='xjapps-btn xjapps-btn-primary'>
                  <KeyRound className='h-4 w-4' />
                  去取 API Key
                  <ArrowRight className='h-3.5 w-3.5' />
                </Link>
                <a
                  href='https://ccswitch.io'
                  target='_blank'
                  rel='noopener noreferrer'
                  className='xjapps-btn'
                >
                  下载 CC Switch
                  <ExternalLink className='h-3.5 w-3.5' />
                </a>
                <Link to='/tools' className='xjapps-btn'>
                  在线工具台
                  <ArrowRight className='h-3.5 w-3.5' />
                </Link>
              </div>
              <p className='xjapps-hero-note'>
                已经装了 CC Switch？在密钥页点<strong>「配置 → 导入 CC Switch」</strong>就能一键写入，不用手填。
              </p>
            </div>
            <div className='xjapps-hero-endpoints'>
              <ConfigRow label='OpenAI Base URL' value={BASE_V1} hint='Chat Completions / Responses 用这个' />
              <ConfigRow label='Anthropic Base URL' value={API_ORIGIN} hint='Claude Code / ZCode 的 Anthropic 协议用这个' />
            </div>
          </section>

          <nav className='xjapps-mobile-nav' aria-label='客户端与接入工具目录'>
            {NAV.map((item) => (
              <a key={item.id} href={`#${item.id}`}>
                {item.label}
              </a>
            ))}
          </nav>

          <div className='xjapps-layout'>
            <aside className='xjapps-side'>
              <nav className='xjapps-side-nav' aria-label='客户端与接入工具目录'>
                <div className='xjapps-side-title'>本页目录</div>
                {NAV.map((item) => (
                  <a key={item.id} href={`#${item.id}`} className='xjapps-side-link'>
                    <span>
                      <b>{item.label}</b>
                      <small>{item.meta}</small>
                    </span>
                  </a>
                ))}
              </nav>
              <div className='xjapps-side-note'>
                <b>没找到你的客户端？</b>
                <p>
                  先在上面搜索工具名；只要支持自定义 OpenAI 兼容地址，填 <code>{BASE_V1}</code> 和 Key 就能用。
                  底层接口看 <Link to='/docs'>API 文档</Link>，常见问题看 <Link to='/help'>帮助中心</Link>。
                </p>
              </div>
            </aside>

            <main className='xjapps-main'>
              <AppsToolDirectory />

              <section id='workbuddy' className='xjapps-panel'>
                <PanelHead
                  icon={<Laptop className='h-[18px] w-[18px]' />}
                  title='WorkBuddy'
                  desc='腾讯 WorkBuddy 桌面端，用自定义模型跑办公和写代码任务。手机端没有自定义模型入口，需在电脑上配置。'
                  badge='OpenAI Chat'
                />
                <ol className='xjapps-steps'>
                  <li>
                    <b>打开模型设置。</b>
                    <span>
                      左下角头像 → <b>设置 → 模型</b>；国际版是 <b>Avatar → System Settings → Models</b>。
                    </span>
                  </li>
                  <li>
                    <b>添加自定义模型。</b>
                    <span>
                      点 <b>添加模型</b>，提供商选 <b>自定义 / Custom</b>。
                    </span>
                  </li>
                  <li>
                    <b>填入地址、Key 和模型名。</b>
                    <span>接口地址填完整路径，模型名填模型广场里的完整 ID。</span>
                  </li>
                  <li>
                    <b>保持「自定义协议」关闭。</b>
                    <span>高级设置里按需勾选<b>工具调用</b>；思考、图片输入按模型能力开启。</span>
                  </li>
                  <li>
                    <b>测试并保存。</b>
                    <span>点 <b>测试连接</b> → 保存 → 回到对话，在模型下拉里选中它，发一句话验证。</span>
                  </li>
                </ol>
                <div className='xjapps-config'>
                  <ConfigRow label='接口地址' value={CHAT_URL} hint='完整 /v1/chat/completions 地址；自定义协议保持关闭' />
                  <ConfigRow label='模型名称' value='gpt-6.3-astra-A6' hint='从模型广场复制；不要填自己起的显示名' />
                  <ConfigRow label='API Key' value='在接入中心创建并复制' mono={false} copy={false} hint='sk- 开头；复制完整密钥' />
                </div>
                <div className='xjapps-callout'>
                  <strong>容易踩坑</strong>
                  <span>
                    保存后不会自动把全部对话切过去，要在模型选择器里手动选中；报 401 先查 Key，报 404 查地址和模型名。
                    WorkBuddy 自定义模型只支持 OpenAI Chat Completions，不要填 Anthropic 的 /v1/messages。
                  </span>
                </div>
                <p className='xjapps-inline-tip'>
                  <Plug className='h-3.5 w-3.5' />
                  装了 CC Switch 4.0.38+？可在密钥页点「导入 CC Switch」自动写入 WorkBuddy，省去手填。
                </p>
              </section>

              <section id='zcode' className='xjapps-panel'>
                <PanelHead
                  icon={<Terminal className='h-[18px] w-[18px]' />}
                  title='ZCode'
                  desc='ZCode 桌面 Agent，支持自定义提供商和自动拉取模型列表。Claude 模型走 Anthropic，GPT 等模型走 OpenAI。'
                  badge='Anthropic / OpenAI'
                />
                <ol className='xjapps-steps'>
                  <li>
                    <b>进入模型设置。</b>
                    <span>
                      左下角 <b>设置 → 模型</b>，或在模型选择器进入 <b>Agents 设置 / 模型</b>，在左侧提供商列表底部点
                      <b> 添加提供商</b>。
                    </span>
                  </li>
                  <li>
                    <b>名称填「Astra」。</b>
                    <span>按要用的模型选择对应协议和 Base URL（见下方两套方案）。</span>
                  </li>
                  <li>
                    <b>填 API Key，添加模型。</b>
                    <span>ZCode 会自动拉取可用模型；没拉到时手动点「添加模型」，填完整模型 ID。</span>
                  </li>
                  <li>
                    <b>启用并验证。</b>
                    <span>打开右上角启用开关 → 保存 → 在对话框模型选择器选中 → 发一句话。</span>
                  </li>
                </ol>
                <div className='xjapps-options'>
                  <div className='xjapps-option'>
                    <div className='xjapps-option-title'>方案 A · Claude 模型</div>
                    <ConfigRow label='API 格式' value='Anthropic Messages' mono={false} copy={false} />
                    <ConfigRow label='Base URL' value={API_ORIGIN} hint='不要带 /v1，也不要带 /v1/messages' />
                    <ConfigRow label='模型 ID' value='claude-sonnet-5-5-CO' hint='也可用 claude-opus-5-5-CO / claude-haiku-5-5-CO' />
                  </div>
                  <div className='xjapps-option'>
                    <div className='xjapps-option-title'>方案 B · GPT / 通用模型</div>
                    <ConfigRow label='API 格式' value='Chat Completions 或 Responses' mono={false} copy={false} />
                    <ConfigRow label='Base URL' value={BASE_V1} hint='只填到 /v1，不要带 /chat/completions' />
                    <ConfigRow label='模型 ID' value='gpt-6.3-astra-A6' hint='完整模型 ID；可从模型广场复制' />
                  </div>
                </div>
                <div className='xjapps-callout'>
                  <strong>注意</strong>
                  <span>
                    ZCode 的 Base URL 不追加 /chat/completions；Anthropic 地址不带 /v1，OpenAI 地址带 /v1。
                    模型 ID 后缀不能删。CC Switch 4.0.44+ 一键导入默认走 OpenAI Chat（/v1），Claude 模型想用 Anthropic 原生协议时手动配置或导入后在 ZCode 里改。
                  </span>
                </div>
              </section>

              <section id='codex' className='xjapps-panel'>
                <PanelHead
                  icon={<Terminal className='h-[18px] w-[18px]' />}
                  title='Codex'
                  desc='OpenAI Codex CLI / 桌面端只走 OpenAI Responses 协议，不能填 Chat Completions 地址。'
                  badge='OpenAI Responses'
                />
                <ol className='xjapps-steps'>
                  <li>
                    <b>取 API Key，编辑配置文件。</b>
                    <span>
                      打开 <code>~/.codex/config.toml</code>（Windows：<code>C:\Users\你的用户名\.codex\config.toml</code>），合并下面这段。
                    </span>
                  </li>
                  <li>
                    <b>把 Key 放进环境变量。</b>
                    <span>
                      <code>env_key</code> 写的是变量名，不是把 Key 直接粘进配置文件。设置后重开终端。
                    </span>
                  </li>
                  <li>
                    <b>如果之前登录过 ChatGPT，先退出登录。</b>
                    <span>
                      执行 <code>codex logout</code>，再在项目目录运行 <code>codex</code>，避免回落到 ChatGPT 登录态。
                    </span>
                  </li>
                </ol>
                <CodeBlock title='~/.codex/config.toml' code={CODEX_CONFIG} />
                <div className='xjapps-code-grid'>
                  <CodeBlock title='macOS / Linux（zsh）' code={CODEX_ENV_MAC} />
                  <CodeBlock title='Windows PowerShell' code={CODEX_ENV_WIN} />
                </div>
                <div className='xjapps-callout'>
                  <strong>模型与协议</strong>
                  <span>
                    Base URL 填到 /v1，不要写 /responses 或 /chat/completions。示例 gpt-6.3-astra-A6 支持 Responses；
                    换模型时确认该模型支持 Responses，否则会返回 400 / 404。装了 CC Switch？在密钥页选 Codex 一键导入也可以。
                  </span>
                </div>
              </section>

              <section id='ccswitch' className='xjapps-panel'>
                <PanelHead
                  icon={<Plug className='h-[18px] w-[18px]' />}
                  title='CC Switch 一键导入'
                  desc='把地址、Key 和模型一次写进 Claude Code、Codex、Gemini CLI、WorkBuddy、ZCode，最省事的用法。'
                  badge='推荐'
                />
                <ol className='xjapps-steps'>
                  <li>
                    <b>安装并先打开一次 CC Switch。</b>
                    <span>
                      需要 v4.0.10+；WorkBuddy 需要 v4.0.38+，ZCode 需要 v4.0.44+。
                      <a href='https://ccswitch.io' target='_blank' rel='noopener noreferrer'>
                        下载地址 <ExternalLink className='inline h-3 w-3' />
                      </a>
                    </span>
                  </li>
                  <li>
                    <b>打开本站密钥页。</b>
                    <span>
                      进入 <b>接入中心 → API 密钥</b>，找到要用的 Key，点 <b>配置</b>。
                    </span>
                  </li>
                  <li>
                    <b>点「导入 CC Switch」。</b>
                    <span>
                      在弹窗里选应用（Claude Code / Codex / Gemini CLI / WorkBuddy / ZCode）、填名称并选主模型。
                      Claude 可顺手填 Sonnet / Opus / Haiku 对应的完整模型名。
                    </span>
                  </li>
                  <li>
                    <b>在 CC Switch 里确认导入。</b>
                    <span>
                      浏览器询问时选「打开 CC Switch」，核对地址和 Key 后点导入；是否立即切换按你的需要勾选。
                    </span>
                  </li>
                  <li>
                    <b>回对应应用发一句话验证。</b>
                    <span>Codex 切换后需退出重开；WorkBuddy / ZCode 会直接写入应用配置。</span>
                  </li>
                </ol>
                <div className='xjapps-actions'>
                  <Link to='/developer/keys' className='xjapps-btn xjapps-btn-primary'>
                    <KeyRound className='h-4 w-4' />
                    去密钥页导入
                    <ArrowRight className='h-3.5 w-3.5' />
                  </Link>
                  <a
                    href='https://ccswitch.io'
                    target='_blank'
                    rel='noopener noreferrer'
                    className='xjapps-btn'
                  >
                    打开 CC Switch 官网
                    <ExternalLink className='h-3.5 w-3.5' />
                  </a>
                </div>
                <div className='xjapps-callout'>
                  <strong>安全与常见问题</strong>
                  <span>
                    一条链接只导入一个应用，重复点会导入多份；深链接里包含你的 Key，不要截图或发到公开群。
                    点了没反应，通常是没装 CC Switch 或系统协议未注册，重装并打开一次再试。
                  </span>
                </div>
              </section>

              <section id='claude-code' className='xjapps-panel'>
                <PanelHead
                  icon={<Terminal className='h-[18px] w-[18px]' />}
                  title='Claude Code'
                  desc='Claude Code 原生走 Anthropic Messages，本站 /v1/messages 已实测可用。最省事是 CC Switch，也可以手写环境变量。'
                  badge='Anthropic Messages'
                />
                <ol className='xjapps-steps'>
                  <li>
                    <b>把环境变量加到 shell 配置。</b>
                    <span>
                      写入 <code>~/.zshrc</code> 或 <code>~/.bashrc</code> 后执行 <code>source</code>；Key 用接入中心创建的密钥。
                    </span>
                  </li>
                  <li>
                    <b>重开终端，在项目目录运行 claude。</b>
                    <span>先发一句简单问题，确认模型名和 Key 都生效。</span>
                  </li>
                  <li>
                    <b>换模型只改 ANTHROPIC_MODEL。</b>
                    <span>通过 CC Switch 导入时，把主模型和 Sonnet / Opus / Haiku 槽位都选成完整模型名即可。</span>
                  </li>
                </ol>
                <CodeBlock title='~/.zshrc 或 ~/.bashrc' code={CLAUDE_ENV} />
                <div className='xjapps-callout'>
                  <strong>别填错地址</strong>
                  <span>
                    ANTHROPIC_BASE_URL 填站点根地址，不带 /v1，也不要写 /v1/messages。三个别名变量给 Claude Code
                    内部的小模型和子任务用，能避免它回退到不存在的原版模型名。
                  </span>
                </div>
              </section>

              <section id='protocols' className='xjapps-panel'>
                <PanelHead
                  icon={<Layers className='h-[18px] w-[18px]' />}
                  title='协议与 Base URL 速查'
                  desc='不同客户端要求的地址格式不一样，先看这张表再填。'
                  badge='速查'
                />
                <div className='xjapps-table-wrap'>
                  <table className='xjapps-table'>
                    <thead>
                      <tr>
                        <th>协议</th>
                        <th>客户端填写地址</th>
                        <th>实际请求</th>
                        <th>常见应用</th>
                      </tr>
                    </thead>
                    <tbody>
                      <tr>
                        <td data-label='协议'>OpenAI Chat Completions</td>
                        <td data-label='客户端填写地址'>
                          <code>{BASE_V1}</code>
                        </td>
                        <td data-label='实际请求'>
                          <code>/v1/chat/completions</code>
                        </td>
                        <td data-label='常见应用'>WorkBuddy、ZCode、Chatbox、Cherry Studio</td>
                      </tr>
                      <tr>
                        <td data-label='协议'>OpenAI Responses</td>
                        <td data-label='客户端填写地址'>
                          <code>{BASE_V1}</code>
                        </td>
                        <td data-label='实际请求'>
                          <code>/v1/responses</code>
                        </td>
                        <td data-label='常见应用'>Codex、ZCode（选 Responses）</td>
                      </tr>
                      <tr>
                        <td data-label='协议'>Anthropic Messages</td>
                        <td data-label='客户端填写地址'>
                          <code>{API_ORIGIN}</code>
                        </td>
                        <td data-label='实际请求'>
                          <code>/v1/messages</code>
                        </td>
                        <td data-label='常见应用'>Claude Code、ZCode（选 Anthropic）</td>
                      </tr>
                    </tbody>
                  </table>
                </div>
                <p className='xjapps-footnote'>
                  示例模型：<code>gpt-6.3-astra-A6</code>、<code>claude-sonnet-5-5-CO</code>。
                  更多模型和计费见 <Link to='/models'>模型广场</Link>，底层参数和错误码见 <Link to='/docs'>API 文档</Link>，或直接搜索 <Link to='/apps'>客户端与工具目录</Link> 中的 80+ 工具。
                </p>
              </section>
            </main>
          </div>
        </div>
      </PageTransition>
    </PublicLayout>
  )
}

const APPS_CSS = `
.xjapps { --ink:#0a1020; --muted:#5b667a; --line:rgba(10,16,32,.09); --card:rgba(255,255,255,.78); --soft:#f4f5f7; --code:#0b1220; --codeink:#dbe4f5; color:var(--ink); }
.dark .xjapps { --ink:#e8eefc; --muted:#93a1bd; --line:rgba(148,172,226,.16); --card:rgba(20,28,44,.68); --soft:rgba(255,255,255,.05); }
.xjapps * { box-sizing:border-box; }
.xjapps a { color:inherit; }
.xjapps-header { display:flex; align-items:flex-start; justify-content:space-between; gap:16px; border-bottom:1px solid var(--line); padding-bottom:18px; margin-bottom:18px; }
.xjapps-eyebrow { display:flex; align-items:center; flex-wrap:wrap; gap:8px; font-size:11px; font-weight:600; letter-spacing:.12em; text-transform:uppercase; color:var(--xjv-accent, #4f6bff); }
.xjapps-dot { width:4px; height:4px; border-radius:50%; background:currentColor; opacity:.4; }
.xjapps-header h1 { margin:8px 0 7px; font-size:28px; line-height:1.2; font-weight:700; letter-spacing:-.015em; color:var(--ink); }
.xjapps-sub { margin:0; max-width:760px; font-size:13.5px; line-height:1.75; color:var(--muted); }
.xjapps-back { flex:none; display:inline-flex; align-items:center; gap:6px; padding:7px 12px; border:1px solid var(--line); border-radius:999px; font-size:12px; color:var(--muted); text-decoration:none; background:var(--card); }
.xjapps-back:hover { color:var(--ink); border-color:rgba(10,16,32,.22); }
.xjapps-hero { display:grid; grid-template-columns:minmax(0,1fr) minmax(320px,.95fr); gap:24px; padding:22px 24px; border:1px solid var(--line); border-radius:20px; background:var(--card); }
.xjapps-kicker { display:inline-block; font-size:11px; font-weight:600; letter-spacing:.08em; color:var(--muted); text-transform:uppercase; }
.xjapps-hero h2 { margin:5px 0 8px; font-size:20px; line-height:1.35; font-weight:700; letter-spacing:-.01em; color:var(--ink); }
.xjapps-hero-copy p { margin:0; font-size:13px; line-height:1.75; color:var(--muted); }
.xjapps-hero-note { margin-top:14px !important; font-size:12px !important; }
.xjapps-hero-note strong { color:var(--ink); font-weight:600; }
.xjapps-actions { display:flex; flex-wrap:wrap; gap:9px; margin-top:16px; }
.xjapps-btn { display:inline-flex; align-items:center; gap:6px; padding:9px 14px; border:1px solid var(--line); border-radius:11px; background:var(--card); color:var(--ink) !important; font-size:12.5px; font-weight:600; text-decoration:none; transition:border-color .16s ease, background .16s ease; }
.xjapps-btn:hover { border-color:rgba(10,16,32,.25); background:var(--soft); }
.xjapps-btn-primary { background:var(--ink); color:var(--xjv-bg, #fff) !important; border-color:var(--ink); }
.dark .xjapps-btn-primary { color:#0a1020 !important; }
.xjapps-btn-primary:hover { background:var(--ink); opacity:.9; }
.xjapps-hero-endpoints { min-width:0; display:flex; flex-direction:column; justify-content:center; border:1px solid var(--line); border-radius:14px; padding:4px 14px; background:color-mix(in oklab, var(--soft) 55%, transparent); }
.xjapps-mobile-nav { display:none; }
.xjapps-layout { display:grid; grid-template-columns:208px minmax(0,1fr); gap:18px; align-items:start; margin-top:18px; }
.xjapps-side { position:sticky; top:84px; display:flex; flex-direction:column; gap:12px; }
.xjapps-side-nav { padding:12px 10px; border:1px solid var(--line); border-radius:14px; background:var(--card); }
.xjapps-side-title { padding:2px 8px 8px; font-size:10.5px; font-weight:700; letter-spacing:.1em; color:var(--muted); text-transform:uppercase; }
.xjapps-side-link { display:block; padding:8px 9px; border-radius:9px; text-decoration:none; }
.xjapps-side-link:hover { background:var(--soft); }
.xjapps-side-link b { display:block; font-size:12.5px; font-weight:600; color:var(--ink); }
.xjapps-side-link small { display:block; margin-top:2px; font-size:10.5px; color:var(--muted); }
.xjapps-side-note { padding:12px 13px; border:1px solid var(--line); border-radius:14px; background:var(--card); font-size:11.5px; line-height:1.7; color:var(--muted); }
.xjapps-side-note b { display:block; margin-bottom:4px; font-size:12px; color:var(--ink); }
.xjapps-side-note p { margin:0; }
.xjapps-side-note code { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:10.5px; color:var(--ink); overflow-wrap:anywhere; }
.xjapps-side-note a { color:var(--ink); font-weight:600; text-decoration:underline; text-underline-offset:2px; }
.xjapps-main { min-width:0; display:flex; flex-direction:column; gap:16px; }
.xjapps-panel { scroll-margin-top:88px; padding:22px 24px; border:1px solid var(--line); border-radius:18px; background:var(--card); }
.xjapps-panel-head { display:flex; align-items:flex-start; justify-content:space-between; gap:14px; }
.xjapps-panel-title { display:flex; align-items:flex-start; gap:12px; min-width:0; }
.xjapps-icon { flex:none; width:36px; height:36px; border-radius:10px; border:1px solid var(--line); background:var(--soft); display:flex; align-items:center; justify-content:center; color:var(--ink); }
.xjapps-panel h2 { margin:1px 0 4px; font-size:18px; line-height:1.35; font-weight:700; letter-spacing:-.01em; color:var(--ink); }
.xjapps-panel-title p { margin:0; font-size:12.5px; line-height:1.7; color:var(--muted); }
.xjapps-badge { flex:none; padding:4px 8px; border:1px solid var(--line); border-radius:999px; font-size:10.5px; font-weight:600; color:var(--muted); background:var(--soft); white-space:nowrap; }
.xjapps-steps { list-style:none; counter-reset:xjstep; padding:0; margin:16px 0 4px; display:grid; gap:9px; }
.xjapps-steps li { counter-increment:xjstep; position:relative; padding-left:32px; font-size:12.8px; line-height:1.75; color:var(--muted); }
.xjapps-steps li::before { content:counter(xjstep); position:absolute; left:0; top:2px; width:21px; height:21px; border-radius:50%; border:1px solid var(--line); background:var(--soft); color:var(--ink); font-size:10.5px; font-weight:700; display:flex; align-items:center; justify-content:center; }
.xjapps-steps li b { color:var(--ink); font-weight:600; }
.xjapps-steps code, .xjapps-callout code, .xjapps-inline-tip code, .xjapps-footnote code { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:11.5px; padding:1px 4px; border-radius:4px; background:var(--soft); color:var(--ink); }
.xjapps-config, .xjapps-hero-endpoints { }
.xjapps-config { margin-top:14px; border:1px solid var(--line); border-radius:12px; padding:2px 13px; background:color-mix(in oklab, var(--soft) 50%, transparent); }
.xjapps-row { display:grid; grid-template-columns:92px minmax(0,1fr); gap:10px; padding:10px 0; align-items:start; }
.xjapps-row + .xjapps-row { border-top:1px solid var(--line); }
.xjapps-row-label { padding-top:4px; font-size:11px; font-weight:600; color:var(--muted); }
.xjapps-row-body { min-width:0; }
.xjapps-row-value { display:flex; align-items:center; justify-content:space-between; gap:8px; min-width:0; }
.xjapps-row-value code { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:11.8px; line-height:1.55; color:var(--ink); overflow-wrap:anywhere; }
.xjapps-row-value > span { font-size:12.5px; line-height:1.55; color:var(--ink); }
.xjapps-row-body p { margin:4px 0 0; font-size:11px; line-height:1.55; color:var(--muted); }
.xjapps-copy { flex:none; display:inline-flex; align-items:center; gap:4px; padding:4px 7px; border:1px solid var(--line); border-radius:7px; background:var(--card); color:var(--muted); font-size:10.5px; cursor:pointer; }
.xjapps-copy:hover { color:var(--ink); border-color:rgba(10,16,32,.22); }
.xjapps-options { display:grid; grid-template-columns:1fr 1fr; gap:12px; margin-top:14px; }
.xjapps-option { border:1px solid var(--line); border-radius:13px; padding:12px 13px 2px; background:color-mix(in oklab, var(--soft) 42%, transparent); }
.xjapps-option-title { margin-bottom:4px; font-size:12px; font-weight:700; color:var(--ink); }
.xjapps-option .xjapps-row { grid-template-columns:1fr; gap:3px; }
.xjapps-option .xjapps-row-label { padding-top:0; }
.xjapps-option .xjapps-row-value { align-items:flex-start; }
.xjapps-callout { margin-top:14px; padding:11px 13px; border-left:2px solid #b45309; border-radius:0 10px 10px 0; background:rgba(180,83,9,.07); display:flex; flex-direction:column; gap:3px; font-size:12px; line-height:1.7; color:var(--muted); }
.xjapps-callout strong { color:#92400e; font-size:11.5px; font-weight:700; }
.dark .xjapps-callout { background:rgba(240,196,100,.08); }
.dark .xjapps-callout strong { color:#f0c464; }
.xjapps-inline-tip { display:flex; align-items:flex-start; gap:6px; margin:12px 0 0; font-size:11.5px; line-height:1.65; color:var(--muted); }
.xjapps-inline-tip svg { flex:none; margin-top:2px; }
.xjapps-code { margin-top:14px; border-radius:13px; overflow:hidden; border:1px solid rgba(10,16,32,.12); background:var(--code); }
.xjapps-code-head { display:flex; align-items:center; justify-content:space-between; gap:10px; padding:8px 12px; border-bottom:1px solid rgba(255,255,255,.1); color:#aebbd3; font-size:11px; font-family:ui-monospace,SFMono-Regular,Menlo,monospace; }
.xjapps-code-head .xjapps-copy { background:rgba(255,255,255,.06); border-color:rgba(255,255,255,.16); color:#dbe4f5; }
.xjapps-code pre { margin:0; padding:13px 14px; overflow-x:auto; }
.xjapps-code code { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:11.8px; line-height:1.7; color:var(--codeink); white-space:pre-wrap; overflow-wrap:anywhere; word-break:break-word; }
.xjapps-code-grid { display:grid; grid-template-columns:1fr 1fr; gap:12px; }
.xjapps-code-grid .xjapps-code { margin-top:12px; }
.xjapps-table-wrap { margin-top:14px; overflow-x:auto; border:1px solid var(--line); border-radius:12px; }
.xjapps-table { width:100%; border-collapse:collapse; min-width:620px; font-size:12px; }
.xjapps-table th, .xjapps-table td { padding:10px 12px; text-align:left; vertical-align:top; border-bottom:1px solid var(--line); }
.xjapps-table th { font-size:10.5px; letter-spacing:.05em; color:var(--muted); font-weight:700; background:var(--soft); }
.xjapps-table th:nth-child(2), .xjapps-table td:nth-child(2), .xjapps-table th:nth-child(3), .xjapps-table td:nth-child(3) { white-space:nowrap; }
.xjapps-table tr:last-child td { border-bottom:none; }
.xjapps-table td { color:var(--muted); line-height:1.65; }
.xjapps-table code { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:11px; color:var(--ink); overflow-wrap:anywhere; }
.xjapps-footnote { margin:12px 0 0; font-size:11.5px; line-height:1.75; color:var(--muted); }
.xjapps-footnote a { color:var(--ink); font-weight:600; text-decoration:underline; text-underline-offset:2px; }
@media (max-width: 960px) {
  .xjapps-hero { grid-template-columns:1fr; gap:16px; padding:18px 16px; }
  .xjapps-layout { grid-template-columns:1fr; margin-top:12px; }
  .xjapps-side { display:none; }
  .xjapps-mobile-nav { display:flex; gap:8px; overflow-x:auto; margin:14px 0 2px; padding-bottom:2px; scrollbar-width:none; }
  .xjapps-mobile-nav::-webkit-scrollbar { display:none; }
  .xjapps-mobile-nav a { flex:none; padding:7px 11px; border:1px solid var(--line); border-radius:999px; background:var(--card); font-size:11.5px; font-weight:600; color:var(--ink); text-decoration:none; }
  .xjapps-options, .xjapps-code-grid { grid-template-columns:1fr; }
  .xjapps-code-grid .xjapps-code { margin-top:0; }
  .xjapps-code-grid { margin-top:12px; }
}
@media (max-width: 620px) {
  .xjapps-copy { min-height:36px; padding:8px 10px; font-size:11px; }
  .xjapps-mobile-nav a { min-height:40px; display:inline-flex; align-items:center; }
  .xjapps-header { flex-direction:column-reverse; gap:10px; padding-bottom:14px; }
  .xjapps-back { align-self:flex-start; }
  .xjapps-header h1 { font-size:23px; }
  .xjapps-panel { padding:18px 15px; border-radius:16px; }
  .xjapps-panel-head { flex-direction:column; gap:8px; }
  .xjapps-row { grid-template-columns:1fr; gap:3px; }
  .xjapps-row-label { padding-top:0; }
  .xjapps-row-value { align-items:flex-start; }
  .xjapps-option .xjapps-row { grid-template-columns:1fr; }
  .xjapps-code pre { padding:11px 12px; }
  .xjapps-code code { font-size:11px; }
  .xjapps-table-wrap { overflow-x:visible; border-radius:12px; }
  .xjapps-table { min-width:0; display:block; }
  .xjapps-table thead { display:none; }
  .xjapps-table tbody { display:block; }
  .xjapps-table tr { display:block; padding:10px 12px; border-bottom:1px solid var(--line); }
  .xjapps-table tr:last-child { border-bottom:none; }
  .xjapps-table td { display:grid; grid-template-columns:82px minmax(0,1fr); gap:8px; padding:4px 0; border-bottom:none; line-height:1.6; white-space:normal; }
  .xjapps-table td::before { content:attr(data-label); font-size:10.5px; font-weight:700; color:var(--muted); }
  .xjapps-table code { font-size:10px; overflow-wrap:normal; word-break:normal; }
  .xjapps-hero h2 { font-size:18px; }
  .xjapps-btn { flex:1 1 auto; justify-content:center; }
}
`