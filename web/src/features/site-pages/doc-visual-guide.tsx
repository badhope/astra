/* 图文教程：真实界面截图 + 可放大预览，供指南 / 文档 / 帮助共用 */
import { ArrowRight, ArrowUpRight, Camera, ChevronLeft, ChevronRight, Smartphone, X, ZoomIn } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { createPortal } from 'react-dom'

import accessImg from '@/assets/tutorial/access.webp'
import homeImg from '@/assets/tutorial/home.webp'
import keysImg from '@/assets/tutorial/keys.webp'
import mobileHomeImg from '@/assets/tutorial/mobile-home.webp'
import mobileKeysImg from '@/assets/tutorial/mobile-keys.webp'
import modelsImg from '@/assets/tutorial/models.webp'
import playgroundImg from '@/assets/tutorial/playground.webp'
import supportImg from '@/assets/tutorial/support.webp'
import walletImg from '@/assets/tutorial/wallet.webp'

import './doc-visual-guide.css'

type GuideKind = 'guide' | 'docs' | 'help'

type QuickLink = { label: string; href: string }
type StepLink = { label: string; href: string }
type VisualStep = {
  title: string
  desc: string
  img: string
  alt: string
  link?: StepLink
}
type MobileShot = { img: string; alt: string; label: string }

type GuideMeta = {
  kicker: string
  title: string
  intro: string
  note: string
  cols: 2 | 3 | 4
  quickLinks: QuickLink[]
  steps: VisualStep[]
  mobile?: { title: string; desc: string; shots: MobileShot[] }
}

const GUIDES: Record<GuideKind, GuideMeta> = {
  guide: {
    kicker: '图文上手 · 真实界面截图',
    title: '第一次用？照着这 6 步走',
    intro: '不用先研究文档。每一步在哪个页面、点哪个按钮，都配了本站真实界面截图；点图片可以放大看细节。',
    note: '想聊天：进「对话」填自己的中转 Key，聊天不占本站余额。想用本站模型和余额：按第 2～5 步接 API，密钥当密码保管，别发给别人。',
    cols: 3,
    quickLinks: [
      { label: '现在去接入', href: '/developer' },
      { label: '看 API 文档', href: '/docs' },
      { label: '充值与帮助', href: '/help' },
    ],
    steps: [
      {
        title: '首页就是对话入口',
        desc: '输入框直接描述问题或贴入任务，按回车开始；想先看模型、接入客户端或查文档，从下方四张入口卡片进入。',
        img: homeImg,
        alt: 'Astra 首页：对话输入框与模型广场、接入中心、客户端工具、API 文档四张入口卡片',
        link: { label: '去首页看看', href: '/' },
      },
      {
        title: '进入「接入中心」，创建全模型 API 密钥',
        desc: '点左侧「接入中心」→「API 密钥」，点「新建密钥」，默认分组就是全模型分组，保存即可。一把密钥覆盖全部模型，之后可随时单独限额或停用。',
        img: keysImg,
        alt: 'API 密钥页面：新建密钥，默认全模型分组，可在列表中复制密钥信息',
        link: { label: '打开 API 密钥', href: '/developer/keys' },
      },
      {
        title: '复制密钥信息，Base URL 一起带走',
        desc: '点「复制密钥信息」，会同时复制 Base URL 和完整密钥。示例模型名可以先空着——下一步去模型广场挑。',
        img: accessImg,
        alt: '接入中心：Base URL、API 密钥、示例模型与 cURL 示例',
        link: { label: '打开接入中心', href: '/developer' },
      },
      {
        title: '挑一个模型，看价格与缓存',
        desc: '模型广场按线路列出价格、缓存命中率和实测速度。挑好后复制完整模型名（别删后缀），回到接入中心填进「示例模型」，示例代码会自动换成它。',
        img: modelsImg,
        alt: '模型广场：搜索、价格、缓存命中率与速度标签',
        link: { label: '去模型广场', href: '/models' },
      },
      {
        title: '去调试台，真实发一次请求',
        desc: '在调试台选一把密钥、填模型名，点「发送请求」就能看到回复、首字延迟和总耗时，先确认线路通不通。',
        img: playgroundImg,
        alt: 'API 调试台：密钥、模型、用户消息与右侧响应区',
        link: { label: '打开调试台', href: '/developer/playground' },
      },
      {
        title: '余额不够？去钱包买卡密兑换',
        desc: '左侧「钱包」选金额档位购买卡密，拿到兑换码回到「兑换卡密」粘贴即可到账；充值或接口有问题可以提交工单。',
        img: walletImg,
        alt: '钱包页面：购买卡密档位、兑换卡密输入框与帮助入口',
        link: { label: '去钱包充值', href: '/wallet' },
      },
    ],
    mobile: {
      title: '手机上也能用，不是缩小的电脑版',
      desc: '首页、API 密钥、模型广场都单独适配了窄屏：首页输入框直接提问，下方四张入口卡片切换模型、接入、工具与文档，底部导航随时切换，不会横向溢出。',
      shots: [
        { img: mobileHomeImg, alt: '手机端首页：对话输入框与模型广场、接入中心、客户端工具、API 文档入口卡片', label: '首页对话入口' },
        { img: mobileKeysImg, alt: '手机端 API 密钥页：模型 API 密钥卡片、复制密钥信息与新建密钥按钮', label: 'API 密钥' },
      ],
    },
  },
  docs: {
    kicker: '接入前先看图 · 4 步跑通',
    title: 'API 怎么接？只看这 4 步',
    intro: '先把密钥和地址拿到手，再去调试台跑通一次，最后把同样的参数填进你的客户端或代码里。',
    note: 'OpenAI 兼容 Base URL 固定是 https://astra.badhope.top/v1；鉴权用 Bearer 密钥。模型名从模型广场完整复制即可。',
    cols: 4,
    quickLinks: [
      { label: '打开接入中心', href: '/developer' },
      { label: '去调试台', href: '/developer/playground' },
      { label: '看图文新手指南', href: '/guide' },
    ],
    steps: [
      {
        title: '先登录，再创建密钥',
        desc: '未登录先注册/登录；进「接入中心」→「API 密钥」，点「新建密钥」，默认全模型分组直接保存。',
        img: keysImg,
        alt: 'API 密钥页：全模型 API 密钥与复制密钥信息按钮',
        link: { label: 'API 密钥', href: '/developer/keys' },
      },
      {
        title: '复制接入信息',
        desc: '点「复制密钥信息」拿到 Base URL、完整 Key 和示例模型名；不要把完整密钥贴到公开仓库或截图里。',
        img: accessImg,
        alt: '接入中心：Base URL、密钥与 cURL 示例',
        link: { label: '接入中心', href: '/developer' },
      },
      {
        title: '从模型广场复制模型名',
        desc: '在模型广场按价格、缓存命中率和速度挑线路，复制完整模型名（含后缀），不要凭印象手打。',
        img: modelsImg,
        alt: '模型广场：模型列表与缓存、速度标签',
        link: { label: '模型广场', href: '/models' },
      },
      {
        title: '用调试台验证一次',
        desc: '调试台会发真实请求，能看回复、首字延迟与总耗时；跑通后再把同参数抄进自己的代码。',
        img: playgroundImg,
        alt: 'API 调试台：发送请求与响应区',
        link: { label: '调试台', href: '/developer/playground' },
      },
    ],
  },
  help: {
    kicker: '充值与售后 · 看图处理',
    title: '充值、卡密、售后，看这两张图',
    intro: '大部分问题在「钱包」和「工单」两页就能解决；找不到入口时，按下面的截图对照位置。',
    note: '充值走站内「钱包」→ 选档位购买卡密 → 回站内「兑换卡密」。付款后卡密丢了，用下单手机号去发卡平台找回；兑换失败请保留卡密原文和报错截图再提工单。',
    cols: 2,
    quickLinks: [
      { label: '去钱包充值', href: '/wallet' },
      { label: '提交工单', href: '/support' },
      { label: '看新手指南', href: '/guide' },
    ],
    steps: [
      {
        title: '钱包：选档位买卡密，回来兑换',
        desc: '「钱包」里选金额档位去发卡平台付款，拿到兑换码后在右侧框里粘贴并点「兑换额度」。',
        img: walletImg,
        alt: '钱包页面：购买卡密档位与兑换卡密输入框',
        link: { label: '打开钱包', href: '/wallet' },
      },
      {
        title: '工单：说清楚问题，回复直接看',
        desc: '点「新建工单」，写清时间、订单号、卡密或报错信息；管理员回复会直接出现在工单里，紧急问题可加 QQ 群。',
        img: supportImg,
        alt: '工单页面：新建工单按钮与空状态说明',
        link: { label: '去提交工单', href: '/support' },
      },
    ],
  },
}

type ZoomShot = { img: string; alt: string; caption: string; phone?: boolean }

export function DocVisualGuide({ kind }: { kind: GuideKind }) {
  const meta = GUIDES[kind]
  const [collapsed, setCollapsed] = useState(false)
  const [zoomIndex, setZoomIndex] = useState<number | null>(null)

  const shots: ZoomShot[] = [
    ...meta.steps.map((s) => ({ img: s.img, alt: s.alt, caption: s.title })),
    ...(meta.mobile?.shots.map((s) => ({ img: s.img, alt: s.alt, caption: s.label, phone: true })) || []),
  ]
  const zoomCount = shots.length

  const closeZoom = useCallback(() => setZoomIndex(null), [])
  const stepZoom = useCallback(
    (delta: number) => {
      setZoomIndex((cur) => {
        if (cur === null) return cur
        return (cur + delta + zoomCount) % zoomCount
      })
    },
    [zoomCount]
  )

  useEffect(() => {
    if (zoomIndex === null) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') closeZoom()
      if (e.key === 'ArrowLeft') stepZoom(-1)
      if (e.key === 'ArrowRight') stepZoom(1)
    }
    const prevOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    window.addEventListener('keydown', onKey)
    return () => {
      document.body.style.overflow = prevOverflow
      window.removeEventListener('keydown', onKey)
    }
  }, [zoomIndex, closeZoom, stepZoom])

  const active =
    zoomIndex !== null && shots[zoomIndex]
      ? shots[zoomIndex]
      : null

  return (
    <section className='xvg' aria-labelledby={`xvg-title-${kind}`}>
      <header className='xvg-head'>
        <div className='xvg-head-copy'>
          <div className='xvg-kicker'>
            <Camera className='h-3.5 w-3.5' aria-hidden='true' />
            <span>{meta.kicker}</span>
          </div>
          <h2 id={`xvg-title-${kind}`} className='xvg-title'>
            {meta.title}
          </h2>
          <p className='xvg-intro'>{meta.intro}</p>
        </div>
        <button
          type='button'
          className='xvg-toggle'
          aria-expanded={!collapsed}
          aria-controls={`xvg-body-${kind}`}
          onClick={() => setCollapsed((v) => !v)}
        >
          {collapsed ? '展开图文教程' : '收起图文教程'}
        </button>
      </header>

      {!collapsed && (
        <div id={`xvg-body-${kind}`}>
          <div className='xvg-quick' aria-label='快捷入口'>
            {meta.quickLinks.map((link, i) => (
              <Link
                key={link.href}
                to={link.href as never}
                className={i === 0 ? 'xvg-quick-link xvg-quick-primary' : 'xvg-quick-link'}
              >
                {link.label}
                <ArrowRight className='h-3.5 w-3.5' aria-hidden='true' />
              </Link>
            ))}
            <span className='xvg-quick-tip'>点截图可放大，支持左右切换</span>
          </div>

          <ol className={`xvg-steps xvg-cols-${meta.cols}`}>
            {meta.steps.map((step, i) => (
              <li key={step.title} className='xvg-card'>
                <button
                  type='button'
                  className='xvg-shot'
                  onClick={() => setZoomIndex(i)}
                  aria-label={`放大查看截图：${step.alt}`}
                >
                  <img src={step.img} alt={step.alt} width={1280} height={800} loading='lazy' decoding='async' />
                  <span className='xvg-zoom-hint' aria-hidden='true'>
                    <ZoomIn className='h-3.5 w-3.5' />
                    点击放大
                  </span>
                </button>
                <div className='xvg-card-body'>
                  <div className='xvg-card-title'>
                    <span className='xvg-num' aria-hidden='true'>
                      {String(i + 1).padStart(2, '0')}
                    </span>
                    <h3>{step.title}</h3>
                  </div>
                  <p>{step.desc}</p>
                  {step.link && (
                    <Link to={step.link.href as never} className='xvg-card-link'>
                      {step.link.label}
                      <ArrowUpRight className='h-3.5 w-3.5' aria-hidden='true' />
                    </Link>
                  )}
                </div>
              </li>
            ))}
          </ol>

          {meta.mobile && (
            <div className='xvg-mobile'>
              <div className='xvg-mobile-copy'>
                <div className='xvg-kicker'>
                  <Smartphone className='h-3.5 w-3.5' aria-hidden='true' />
                  <span>手机端原生适配</span>
                </div>
                <h3>{meta.mobile.title}</h3>
                <p>{meta.mobile.desc}</p>
                <div className='xvg-mobile-tags'>
                  <span>聊天</span>
                  <span>API 密钥</span>
                  <span>充值与卡密</span>
                </div>
              </div>
              <div className='xvg-mobile-shots'>
                {meta.mobile.shots.map((shot, idx) => (
                  <button
                    key={shot.label}
                    type='button'
                    className='xvg-phone'
                    onClick={() => setZoomIndex(meta.steps.length + idx)}
                    aria-label={`放大查看手机端截图：${shot.label}`}
                  >
                    <img src={shot.img} alt={shot.alt} width={390} height={844} loading='lazy' decoding='async' />
                    <span className='xvg-phone-label'>{shot.label}</span>
                  </button>
                ))}
              </div>
            </div>
          )}

          <p className='xvg-note'>
            <span>小提示</span>
            {meta.note}
          </p>
        </div>
      )}

      {active && zoomIndex !== null && createPortal(
        <div
          className='xvg-lightbox'
          role='dialog'
          aria-modal='true'
          aria-label={`查看大图：${active.caption}`}
          onClick={(e) => {
            if (e.target === e.currentTarget) closeZoom()
          }}
        >
          <div className='xvg-lightbox-bar'>
            <span className='xvg-lightbox-count'>
              {zoomIndex + 1} / {zoomCount}
            </span>
            <button type='button' className='xvg-lightbox-close' onClick={closeZoom} aria-label='关闭大图' autoFocus>
              <X className='h-5 w-5' />
            </button>
          </div>
          <button
            type='button'
            className='xvg-lightbox-nav xvg-lightbox-prev'
            onClick={() => stepZoom(-1)}
            aria-label='上一张'
          >
            <ChevronLeft className='h-6 w-6' />
          </button>
          <figure className='xvg-lightbox-figure'>
            <img
              key={active.img}
              src={active.img}
              alt={active.alt}
              width={active.phone ? 390 : 1280}
              height={active.phone ? 844 : 800}
              decoding='async'
              className={active.phone ? 'is-phone' : ''}
            />
            <figcaption>{active.caption}</figcaption>
          </figure>
          <button
            type='button'
            className='xvg-lightbox-nav xvg-lightbox-next'
            onClick={() => stepZoom(1)}
            aria-label='下一张'
          >
            <ChevronRight className='h-6 w-6' />
          </button>
        </div>,
        document.body
      )}
    </section>
  )
}