import { Link } from '@tanstack/react-router'
import { copyToClipboard } from '@/lib/copy-to-clipboard'
import {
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

import { PublicLayout } from '@/components/layout/components/public-layout'
import { PageTransition } from '@/components/page-transition'

import { AppsToolDirectory, TOOL_COUNT, TOOL_DIRECTORY_CSS } from './apps-tool-directory'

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
  { id: 'tool-directory', label: '全部工具', meta: `${TOOL_COUNT} 客户端 / 平台` },
  { id: 'workbuddy', label: 'WorkBuddy', meta: 'OpenAI Chat' },
  { id: 'zcode', label: 'ZCode', meta: 'Anthropic / OpenAI' },
  { id: 'codex', label: 'Codex', meta: 'Responses' },
  { id: 'ccswitch', label: 'CC Switch', meta: '一键导入' },
  { id: 'claude-code', label: 'Claude Code', meta: 'Anthropic' },
  { id: 'protocols', label: '参数速查', meta: 'Base URL' },
]


function CopyButton(props: { value: string }) {
  const [copied, setCopied] = useState(false)
  const onCopy = async () => {
    const ok = await copyToClipboard(props.value)
    if (!ok) return
    setCopied(true)
    window.setTimeout(() => setCopied(false), 1500)
  }
  return (
    <button type='button' className='astra-apps-copy' onClick={onCopy} aria-label='复制'>
      {copied ? <Check className='h-3.5 w-3.5' /> : <Copy className='h-3.5 w-3.5' />}
      <span>{copied ? '已复制' : '复制'}</span>
    </button>
  )
}

function ConfigRow(props: { label: string; value: string; hint?: string; copy?: boolean; mono?: boolean }) {
  const { label, value, hint, copy = true, mono = true } = props
  return (
    <div className='astra-apps-row'>
      <span className='astra-apps-row-label'>{label}</span>
      <div className='astra-apps-row-body'>
        <div className='astra-apps-row-value'>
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
    <div className='astra-apps-code'>
      <div className='astra-apps-code-head'>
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
    <div className='astra-apps-panel-head'>
      <div className='astra-apps-panel-title'>
        <span className='astra-apps-icon'>{props.icon}</span>
        <div>
          <h2>{props.title}</h2>
          <p>{props.desc}</p>
        </div>
      </div>
      <span className='astra-apps-badge'>{props.badge}</span>
    </div>
  )
}

export function AppsPage() {
  return (
    <PublicLayout showMainContainer={false}>
      <PageTransition className='astra-apps-page'>
        <style>{APPS_CSS + TOOL_DIRECTORY_CSS}</style>
        <div className='astra-apps'>
          <header className='astra-apps-header'>
            <div className='min-w-0 flex-1'>
              <div className='astra-apps-eyebrow'>
                <span>ASTRA DOCS</span>
                <span className='astra-apps-dot' />
                <span>CLIENTS &amp; TOOLS</span>
              </div>
              <h1>客户端与工具</h1>
              <p className='astra-apps-sub'>
                把 Astra 接进你已经在用的软件：桌面聊天、IDE 与编程 Agent、API 调试、自动化和知识库，都可以用同一个 Base URL 与 API Key。共 {TOOL_COUNT} 个接入入口，支持搜索、按类别与地区筛选。
              </p>
            </div>
            <div className='astra-apps-header-actions'>
              <Link to='/docs' className='astra-apps-btn'>
                API 文档
                <ExternalLink className='h-3.5 w-3.5' />
              </Link>
              <Link to='/developer/keys' className='astra-apps-btn astra-apps-btn-primary'>
                去创建 API Key
                <ArrowRight className='h-3.5 w-3.5' />
              </Link>
            </div>
          </header>

          <section className='astra-apps-hero astra-apps-setup-band'>
            <div className='astra-apps-hero-copy'>
              <span className='astra-apps-kicker'>先拿通用参数</span>
              <h2>三步接入<br />任何主流客户端</h2>
              <p>
                不用先记一堆地址。选协议、填地址、挑模型名，三件事对上就能跑通；不确定时优先用 OpenAI 兼容模式。
              </p>
              <div className='astra-apps-setup-points'>
                <div className='astra-apps-setup-point'><span className='num'>01</span><div><b>选协议</b>OpenAI 最通用；Claude Code / ZCode 走 Anthropic。</div></div>
                <div className='astra-apps-setup-point'><span className='num'>02</span><div><b>填地址</b>Base URL + 密钥，全站一个 Key 通用。</div></div>
                <div className='astra-apps-setup-point'><span className='num'>03</span><div><b>选模型</b>从模型广场复制带后缀的完整名字。</div></div>
              </div>
              <div className='astra-apps-actions'>
                <Link to='/developer/keys' className='astra-apps-btn astra-apps-btn-primary'>
                  <KeyRound className='h-4 w-4' />
                  去取 API Key
                  <ArrowRight className='h-3.5 w-3.5' />
                </Link>
                <Link to='/tools' className='astra-apps-btn'>
                  在线工具台
                  <ArrowRight className='h-3.5 w-3.5' />
                </Link>
                <a href='https://ccswitch.io' target='_blank' rel='noopener noreferrer' className='astra-apps-btn'>
                  下载 CC Switch
                  <ExternalLink className='h-3.5 w-3.5' />
                </a>
              </div>
              <p className='astra-apps-hero-note'>
                已经装了 CC Switch？在密钥页点<strong>「配置 → 导入 CC Switch」</strong>就能一键写入，不用手填。
              </p>
            </div>
            <div className='astra-apps-proto-grid'>
              <div className='astra-apps-proto-card'>
                <div className='astra-apps-proto-head'>OpenAI 兼容 <span className='astra-apps-badge'>最通用</span></div>
                <div className='astra-apps-proto-url'><code>{BASE_V1}</code><CopyButton value={BASE_V1} /></div>
                <p>Chat Completions / Responses · 适用于 Cherry Studio、Chatbox、Cursor、Cline、Dify。</p>
              </div>
              <div className='astra-apps-proto-card'>
                <div className='astra-apps-proto-head'>Anthropic / Gemini 原生 <span className='astra-apps-badge astra-apps-badge-amber'>原生</span></div>
                <div className='astra-apps-proto-url'><code>{API_ORIGIN}</code><CopyButton value={API_ORIGIN} /></div>
                <p>Messages 路径由客户端自动拼接 · 适用于 Claude Code、ZCode、Claude 原生客户端。</p>
              </div>
            </div>
          </section>

          <nav className='astra-apps-mobile-nav' aria-label='客户端与接入工具目录'>
            {NAV.map((item) => (
              <a key={item.id} href={`#${item.id}`}>
                {item.label}
              </a>
            ))}
          </nav>

          <div className='astra-apps-layout'>
            <div className='astra-apps-main'>
              <AppsToolDirectory />

              <section id='workbuddy' className='astra-apps-panel'>
                <PanelHead
                  icon={<Laptop className='h-[18px] w-[18px]' />}
                  title='WorkBuddy'
                  desc='腾讯 WorkBuddy 桌面端，用自定义模型跑办公和写代码任务。手机端没有自定义模型入口，需在电脑上配置。'
                  badge='OpenAI Chat'
                />
                <ol className='astra-apps-steps'>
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
                <div className='astra-apps-config'>
                  <ConfigRow label='接口地址' value={CHAT_URL} hint='完整 /v1/chat/completions 地址；自定义协议保持关闭' />
                  <ConfigRow label='模型名称' value='gpt-6.3-astra-A6' hint='从模型广场复制；不要填自己起的显示名' />
                  <ConfigRow label='API Key' value='在接入中心创建并复制' mono={false} copy={false} hint='sk- 开头；复制完整密钥' />
                </div>
                <div className='astra-apps-callout'>
                  <strong>容易踩坑</strong>
                  <span>
                    保存后不会自动把全部对话切过去，要在模型选择器里手动选中；报 401 先查 Key，报 404 查地址和模型名。
                    WorkBuddy 自定义模型只支持 OpenAI Chat Completions，不要填 Anthropic 的 /v1/messages。
                  </span>
                </div>
                <p className='astra-apps-inline-tip'>
                  <Plug className='h-3.5 w-3.5' />
                  装了 CC Switch 4.0.38+？可在密钥页点「导入 CC Switch」自动写入 WorkBuddy，省去手填。
                </p>
              </section>

              <section id='zcode' className='astra-apps-panel'>
                <PanelHead
                  icon={<Terminal className='h-[18px] w-[18px]' />}
                  title='ZCode'
                  desc='ZCode 桌面 Agent，支持自定义提供商和自动拉取模型列表。Claude 模型走 Anthropic，GPT 等模型走 OpenAI。'
                  badge='Anthropic / OpenAI'
                />
                <ol className='astra-apps-steps'>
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
                <div className='astra-apps-options'>
                  <div className='astra-apps-option'>
                    <div className='astra-apps-option-title'>方案 A · Claude 模型</div>
                    <ConfigRow label='API 格式' value='Anthropic Messages' mono={false} copy={false} />
                    <ConfigRow label='Base URL' value={API_ORIGIN} hint='不要带 /v1，也不要带 /v1/messages' />
                    <ConfigRow label='模型 ID' value='claude-sonnet-5-5-CO' hint='也可用 claude-opus-5-5-CO / claude-haiku-5-5-CO' />
                  </div>
                  <div className='astra-apps-option'>
                    <div className='astra-apps-option-title'>方案 B · GPT / 通用模型</div>
                    <ConfigRow label='API 格式' value='Chat Completions 或 Responses' mono={false} copy={false} />
                    <ConfigRow label='Base URL' value={BASE_V1} hint='只填到 /v1，不要带 /chat/completions' />
                    <ConfigRow label='模型 ID' value='gpt-6.3-astra-A6' hint='完整模型 ID；可从模型广场复制' />
                  </div>
                </div>
                <div className='astra-apps-callout'>
                  <strong>注意</strong>
                  <span>
                    ZCode 的 Base URL 不追加 /chat/completions；Anthropic 地址不带 /v1，OpenAI 地址带 /v1。
                    模型 ID 后缀不能删。CC Switch 4.0.44+ 一键导入默认走 OpenAI Chat（/v1），Claude 模型想用 Anthropic 原生协议时手动配置或导入后在 ZCode 里改。
                  </span>
                </div>
              </section>

              <section id='codex' className='astra-apps-panel'>
                <PanelHead
                  icon={<Terminal className='h-[18px] w-[18px]' />}
                  title='Codex'
                  desc='OpenAI Codex CLI / 桌面端只走 OpenAI Responses 协议，不能填 Chat Completions 地址。'
                  badge='OpenAI Responses'
                />
                <ol className='astra-apps-steps'>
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
                <div className='astra-apps-code-grid'>
                  <CodeBlock title='macOS / Linux（zsh）' code={CODEX_ENV_MAC} />
                  <CodeBlock title='Windows PowerShell' code={CODEX_ENV_WIN} />
                </div>
                <div className='astra-apps-callout'>
                  <strong>模型与协议</strong>
                  <span>
                    Base URL 填到 /v1，不要写 /responses 或 /chat/completions。示例 gpt-6.3-astra-A6 支持 Responses；
                    换模型时确认该模型支持 Responses，否则会返回 400 / 404。装了 CC Switch？在密钥页选 Codex 一键导入也可以。
                  </span>
                </div>
              </section>

              <section id='ccswitch' className='astra-apps-panel'>
                <PanelHead
                  icon={<Plug className='h-[18px] w-[18px]' />}
                  title='CC Switch 一键导入'
                  desc='把地址、Key 和模型一次写进 Claude Code、Codex、Gemini CLI、WorkBuddy、ZCode，最省事的用法。'
                  badge='推荐'
                />
                <ol className='astra-apps-steps'>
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
                <div className='astra-apps-actions'>
                  <Link to='/developer/keys' className='astra-apps-btn astra-apps-btn-primary'>
                    <KeyRound className='h-4 w-4' />
                    去密钥页导入
                    <ArrowRight className='h-3.5 w-3.5' />
                  </Link>
                  <a
                    href='https://ccswitch.io'
                    target='_blank'
                    rel='noopener noreferrer'
                    className='astra-apps-btn'
                  >
                    打开 CC Switch 官网
                    <ExternalLink className='h-3.5 w-3.5' />
                  </a>
                </div>
                <div className='astra-apps-callout'>
                  <strong>安全与常见问题</strong>
                  <span>
                    一条链接只导入一个应用，重复点会导入多份；深链接里包含你的 Key，不要截图或发到公开群。
                    点了没反应，通常是没装 CC Switch 或系统协议未注册，重装并打开一次再试。
                  </span>
                </div>
              </section>

              <section id='claude-code' className='astra-apps-panel'>
                <PanelHead
                  icon={<Terminal className='h-[18px] w-[18px]' />}
                  title='Claude Code'
                  desc='Claude Code 原生走 Anthropic Messages，本站 /v1/messages 已实测可用。最省事是 CC Switch，也可以手写环境变量。'
                  badge='Anthropic Messages'
                />
                <ol className='astra-apps-steps'>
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
                <div className='astra-apps-callout'>
                  <strong>别填错地址</strong>
                  <span>
                    ANTHROPIC_BASE_URL 填站点根地址，不带 /v1，也不要写 /v1/messages。三个别名变量给 Claude Code
                    内部的小模型和子任务用，能避免它回退到不存在的原版模型名。
                  </span>
                </div>
              </section>

              <section id='protocols' className='astra-apps-panel'>
                <PanelHead
                  icon={<Layers className='h-[18px] w-[18px]' />}
                  title='协议与 Base URL 速查'
                  desc='不同客户端要求的地址格式不一样，先看这张表再填。'
                  badge='速查'
                />
                <div className='astra-apps-table-wrap'>
                  <table className='astra-apps-table'>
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
                <p className='astra-apps-footnote'>
                  示例模型：<code>gpt-6.3-astra-A6</code>、<code>claude-sonnet-5-5-CO</code>。
                  更多模型和计费见 <Link to='/models'>模型广场</Link>，底层参数和错误码见 <Link to='/docs'>API 文档</Link>，或直接搜索 <Link to='/apps'>客户端与工具目录</Link> 中的 {TOOL_COUNT} 个工具。
                </p>
              </section>
            </div>
          </div>
        </div>
      </PageTransition>
    </PublicLayout>
  )
}

const APPS_CSS = `
.astra-apps-page { max-width: 1220px; margin: 0 auto; padding: 28px 36px 48px; }
.astra-apps { --ink:var(--astra-v-ink); --muted:var(--astra-v-sub); --line:var(--astra-v-line); --card:var(--astra-v-surface); --soft:var(--astra-v-hover); --code:#1d1e18; --codeink:#e8e5db; color:var(--ink); }
.astra-apps * { box-sizing:border-box; }
.astra-apps a { color:inherit; }
.astra-apps-header { display:flex; align-items:flex-end; justify-content:space-between; gap:18px; margin-bottom:18px; }
.astra-apps-eyebrow { display:flex; align-items:center; flex-wrap:wrap; gap:8px; font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:10px; font-weight:600; letter-spacing:.16em; text-transform:uppercase; color:var(--aw-blue); }
.astra-apps-dot { width:4px; height:4px; border-radius:50%; background:currentColor; opacity:.4; }
.astra-apps-header h1 { margin:8px 0 7px; font-family:var(--aw-serif); font-size:clamp(30px,3vw,42px); line-height:1.15; font-weight:700; letter-spacing:-.04em; color:var(--ink); }
.astra-apps-sub { margin:0; max-width:680px; font-size:13px; line-height:1.75; color:var(--muted); }
.astra-apps-header-actions { flex:none; display:flex; align-items:center; gap:8px; flex-wrap:wrap; }
.astra-apps-btn { display:inline-flex; align-items:center; justify-content:center; gap:6px; min-height:36px; padding:8px 13px; border:1px solid var(--line); border-radius:10px; background:var(--card); color:var(--ink) !important; font-size:12px; font-weight:600; text-decoration:none; transition:border-color .16s ease, background .16s ease; }
.astra-apps-btn:hover { border-color:#c8c0b1; background:var(--soft); }
.astra-apps-btn-primary { background:var(--ink); color:var(--astra-v-surface) !important; border-color:var(--ink); }
.astra-apps-btn-primary:hover { background:var(--ink); opacity:.92; }
.astra-apps-hero { display:grid; grid-template-columns:minmax(0,1.05fr) minmax(340px,.95fr); gap:24px; padding:22px 24px; border:1px solid var(--line); border-radius:16px; background:linear-gradient(135deg,var(--card),color-mix(in oklab,var(--card) 86%,#ebe8f7)); box-shadow:var(--aw-card-shadow); }
.astra-apps-kicker { display:inline-block; font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:9.5px; font-weight:600; letter-spacing:.1em; color:var(--aw-blue); text-transform:uppercase; }
.astra-apps-hero h2 { margin:8px 0 9px; font-family:var(--aw-serif); font-size:27px; line-height:1.3; font-weight:700; letter-spacing:-.03em; color:var(--ink); }
.astra-apps-hero-copy p { margin:0; font-size:12px; line-height:1.75; color:var(--muted); max-width:480px; }
.astra-apps-setup-points { display:grid; grid-template-columns:repeat(3,minmax(0,1fr)); gap:12px; margin-top:15px; }
.astra-apps-setup-point { display:flex; align-items:flex-start; gap:7px; font-size:10px; line-height:1.6; color:var(--muted); }
.astra-apps-setup-point b { display:block; font-size:10.5px; color:var(--ink); margin-bottom:2px; }
.astra-apps-setup-point .num { flex:none; margin-top:1px; font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:9px; color:var(--aw-blue); font-weight:700; }
.astra-apps-actions { display:flex; flex-wrap:wrap; gap:8px; margin-top:15px; }
.astra-apps-hero-note { margin-top:11px !important; font-size:10.5px !important; }
.astra-apps-hero-note strong { color:var(--ink); font-weight:600; }
.astra-apps-proto-grid { display:grid; grid-template-columns:1fr 1fr; gap:10px; align-content:center; }
.astra-apps-proto-card { min-width:0; padding:13px; border:1px solid var(--line-soft); border-radius:12px; background:color-mix(in oklab,var(--card) 74%,transparent); }
.astra-apps-proto-head { display:flex; align-items:center; justify-content:space-between; gap:6px; font-size:10.5px; font-weight:700; }
.astra-apps-proto-card p { margin:7px 0 0; font-size:9.5px; line-height:1.6; color:var(--muted); }
.astra-apps-proto-url { display:flex; align-items:center; justify-content:space-between; gap:6px; margin-top:8px; padding:6px 7px; border:1px solid var(--line-soft); border-radius:7px; background:var(--astra-v-paper); min-width:0; }
.astra-apps-proto-url code { min-width:0; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:9.5px; color:var(--ink); }
.astra-apps-copy { flex:none; display:inline-flex; align-items:center; gap:4px; min-height:28px; padding:4px 8px; border:1px solid var(--line); border-radius:7px; background:var(--card); color:var(--muted); font-size:10px; cursor:pointer; }
.astra-apps-copy:hover { color:var(--ink); border-color:#c8c0b1; }
.astra-apps-proto-url .astra-apps-copy span { display:none; }
.astra-apps-mobile-nav { display:flex; gap:7px; overflow-x:auto; margin:0 0 14px; padding-bottom:2px; scrollbar-width:none; }
.astra-apps-mobile-nav::-webkit-scrollbar { display:none; }
.astra-apps-mobile-nav a { flex:none; display:inline-flex; align-items:center; min-height:32px; padding:6px 11px; border:1px solid var(--line); border-radius:999px; background:var(--card); font-size:11px; font-weight:600; color:var(--ink); text-decoration:none; }
.astra-apps-mobile-nav a:hover { background:var(--soft); }
.astra-apps-layout { display:block; margin-top:0; }
.astra-apps-main { min-width:0; display:flex; flex-direction:column; gap:14px; }
.astra-apps-panel { scroll-margin-top:88px; padding:22px 24px; border:1px solid var(--line); border-radius:16px; background:color-mix(in oklab,var(--card) 78%,transparent); box-shadow:var(--aw-card-shadow); }
.astra-apps-panel-head { display:flex; align-items:flex-start; justify-content:space-between; gap:14px; }
.astra-apps-panel-title { display:flex; align-items:flex-start; gap:12px; min-width:0; }
.astra-apps-icon { flex:none; width:36px; height:36px; border-radius:10px; border:1px solid var(--line-soft); background:var(--soft); display:flex; align-items:center; justify-content:center; color:var(--ink); }
.astra-apps-panel h2 { margin:1px 0 4px; font-family:var(--aw-serif); font-size:21px; line-height:1.3; font-weight:700; letter-spacing:-.025em; color:var(--ink); }
.astra-apps-panel-title p { margin:0; font-size:11.5px; line-height:1.7; color:var(--muted); }
.astra-apps-badge { flex:none; padding:3px 8px; border:1px solid var(--line); border-radius:999px; font-size:9.5px; font-weight:600; color:var(--muted); background:var(--soft); white-space:nowrap; }
.astra-apps-proto-head .astra-apps-badge { color:var(--astra-v-green); background:var(--astra-v-green-soft); border-color:transparent; }
.astra-apps-proto-head .astra-apps-badge-amber { color:#a65712; background:#fbf0e2; }
.dark .astra-apps-proto-head .astra-apps-badge-amber { background:rgba(166,87,18,.18); color:#eebd7c; }
.astra-apps-steps { list-style:none; counter-reset:astrastep; padding:0; margin:16px 0 4px; display:grid; gap:9px; }
.astra-apps-steps li { counter-increment:astrastep; position:relative; padding-left:32px; font-size:12px; line-height:1.75; color:var(--muted); }
.astra-apps-steps li::before { content:counter(astrastep); position:absolute; left:0; top:2px; width:21px; height:21px; border-radius:50%; border:1px solid var(--line); background:var(--soft); color:var(--ink); font-size:10px; font-weight:700; display:flex; align-items:center; justify-content:center; }
.astra-apps-steps li b { color:var(--ink); font-weight:600; }
.astra-apps-steps code, .astra-apps-callout code, .astra-apps-inline-tip code, .astra-apps-footnote code { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:11px; padding:1px 4px; border-radius:4px; background:var(--soft); color:var(--ink); }
.astra-apps-config { margin-top:14px; border:1px solid var(--line-soft); border-radius:12px; padding:2px 13px; background:color-mix(in oklab,var(--soft) 45%,transparent); }
.astra-apps-row { display:grid; grid-template-columns:92px minmax(0,1fr); gap:10px; padding:10px 0; align-items:start; }
.astra-apps-row + .astra-apps-row { border-top:1px solid var(--line-soft); }
.astra-apps-row-label { padding-top:4px; font-size:10.5px; font-weight:600; color:var(--muted); }
.astra-apps-row-body { min-width:0; }
.astra-apps-row-value { display:flex; align-items:center; justify-content:space-between; gap:8px; min-width:0; }
.astra-apps-row-value code { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:11px; line-height:1.55; color:var(--ink); overflow-wrap:anywhere; }
.astra-apps-row-value > span { font-size:12px; line-height:1.55; color:var(--ink); }
.astra-apps-row-body p { margin:4px 0 0; font-size:10.5px; line-height:1.55; color:var(--muted); }
.astra-apps-options { display:grid; grid-template-columns:1fr 1fr; gap:12px; margin-top:14px; }
.astra-apps-option { border:1px solid var(--line-soft); border-radius:13px; padding:12px 13px 2px; background:color-mix(in oklab,var(--soft) 40%,transparent); }
.astra-apps-option-title { margin-bottom:4px; font-size:11.5px; font-weight:700; color:var(--ink); }
.astra-apps-option .astra-apps-row { grid-template-columns:1fr; gap:3px; }
.astra-apps-option .astra-apps-row-label { padding-top:0; }
.astra-apps-option .astra-apps-row-value { align-items:flex-start; }
.astra-apps-callout { margin-top:14px; padding:11px 13px; border-left:2px solid #b45309; border-radius:0 10px 10px 0; background:rgba(180,83,9,.07); display:flex; flex-direction:column; gap:3px; font-size:11.5px; line-height:1.7; color:var(--muted); }
.astra-apps-callout strong { color:#92400e; font-size:11px; font-weight:700; }
.dark .astra-apps-callout { background:rgba(240,196,100,.08); }
.dark .astra-apps-callout strong { color:#f0c464; }
.astra-apps-inline-tip { display:flex; align-items:flex-start; gap:6px; margin:12px 0 0; font-size:11px; line-height:1.65; color:var(--muted); }
.astra-apps-inline-tip svg { flex:none; margin-top:2px; }
.astra-apps-code { margin-top:14px; border-radius:13px; overflow:hidden; border:1px solid #282922; background:var(--code); }
.astra-apps-code-head { display:flex; align-items:center; justify-content:space-between; gap:10px; padding:8px 12px; border-bottom:1px solid rgba(255,255,255,.1); color:#aebbd3; font-size:10.5px; font-family:ui-monospace,SFMono-Regular,Menlo,monospace; }
.astra-apps-code-head .astra-apps-copy { background:rgba(255,255,255,.06); border-color:rgba(255,255,255,.16); color:#dbe4f5; }
.astra-apps-code-head .astra-apps-copy span { display:inline; }
.astra-apps-code pre { margin:0; padding:13px 14px; overflow-x:auto; }
.astra-apps-code code { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:11.5px; line-height:1.7; color:var(--codeink); white-space:pre-wrap; overflow-wrap:anywhere; word-break:break-word; }
.astra-apps-code-grid { display:grid; grid-template-columns:1fr 1fr; gap:12px; }
.astra-apps-code-grid .astra-apps-code { margin-top:12px; }
.astra-apps-table-wrap { margin-top:14px; overflow-x:auto; border:1px solid var(--line-soft); border-radius:12px; }
.astra-apps-table { width:100%; border-collapse:collapse; min-width:620px; font-size:11.5px; }
.astra-apps-table th, .astra-apps-table td { padding:10px 12px; text-align:left; vertical-align:top; border-bottom:1px solid var(--line-soft); }
.astra-apps-table th { font-size:10px; letter-spacing:.05em; color:var(--muted); font-weight:700; background:var(--soft); }
.astra-apps-table th:nth-child(2), .astra-apps-table td:nth-child(2), .astra-apps-table th:nth-child(3), .astra-apps-table td:nth-child(3) { white-space:nowrap; }
.astra-apps-table tr:last-child td { border-bottom:none; }
.astra-apps-table td { color:var(--muted); line-height:1.65; }
.astra-apps-table code { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:10.5px; color:var(--ink); overflow-wrap:anywhere; }
.astra-apps-footnote { margin:12px 0 0; font-size:11px; line-height:1.75; color:var(--muted); }
.astra-apps-footnote a { color:var(--ink); font-weight:600; text-decoration:underline; text-underline-offset:2px; }
@media (max-width: 1080px) {
  .astra-apps-page { padding:24px 24px 40px; }
  .astra-apps-hero { grid-template-columns:1fr; gap:18px; }
  .astra-apps-proto-grid { grid-template-columns:1fr 1fr; }
}
@media (max-width: 760px) {
  .astra-apps-page { padding:18px 14px 90px; }
  .astra-apps-header { flex-direction:column; align-items:flex-start; gap:12px; margin-bottom:14px; }
  .astra-apps-header h1 { font-size:31px; }
  .astra-apps-header-actions { width:100%; }
  .astra-apps-header-actions .astra-apps-btn { flex:1 1 auto; }
  .astra-apps-hero { gap:16px; padding:17px 15px; border-radius:15px; }
  .astra-apps-hero h2 { font-size:23px; }
  .astra-apps-setup-points { grid-template-columns:1fr; gap:8px; }
  .astra-apps-proto-grid { grid-template-columns:1fr; }
  .astra-apps-options, .astra-apps-code-grid { grid-template-columns:1fr; }
  .astra-apps-code-grid .astra-apps-code { margin-top:0; }
  .astra-apps-code-grid { margin-top:12px; }
  .astra-apps-copy { min-height:32px; padding:6px 9px; font-size:10.5px; }
  .astra-apps-panel { padding:17px 15px; border-radius:15px; }
  .astra-apps-panel-head { flex-direction:column; gap:8px; }
  .astra-apps-row { grid-template-columns:1fr; gap:3px; }
  .astra-apps-row-label { padding-top:0; }
  .astra-apps-row-value { align-items:flex-start; }
  .astra-apps-code pre { padding:11px 12px; }
  .astra-apps-code code { font-size:11px; }
  .astra-apps-table-wrap { overflow-x:visible; border-radius:12px; }
  .astra-apps-table { min-width:0; display:block; }
  .astra-apps-table thead { display:none; }
  .astra-apps-table tbody { display:block; }
  .astra-apps-table tr { display:block; padding:10px 12px; border-bottom:1px solid var(--line-soft); }
  .astra-apps-table tr:last-child { border-bottom:none; }
  .astra-apps-table td { display:grid; grid-template-columns:82px minmax(0,1fr); gap:8px; padding:4px 0; border-bottom:none; line-height:1.6; white-space:normal; }
  .astra-apps-table td::before { content:attr(data-label); font-size:10px; font-weight:700; color:var(--muted); }
  .astra-apps-table code { font-size:10px; overflow-wrap:normal; word-break:normal; }
  .astra-apps-btn { flex:1 1 auto; }
  .astra-apps-actions .astra-apps-btn { flex:1 1 auto; }
}
`
