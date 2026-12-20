/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import {
  BadgeDollarSign,
  Banknote,
  Bitcoin,
  CircleDollarSign,
  Coins,
  CreditCard,
  Landmark,
  QrCode,
  Smartphone,
  WalletCards,
  type LucideIcon,
} from 'lucide-react'
import type { SVGProps } from 'react'

/**
 * 轻量图标映射层。
 *
 * 旧实现按需动态加载 32 套 react-icons 全量图标包，生产构建因此多出
 * 40+ MB 异步 chunk；支付方式图标实际只需要“卡 / 钱包 / 银行 / 二维码”
 * 这几类语义。这里统一映射到按需打包的 Lucide 图标，保留旧图标名的
 * 兼容性，同时把无效或未知图标名安全地渲染为空。
 */
const EXACT_ICONS: Record<string, LucideIcon> = {
  SiAlipay: BadgeDollarSign,
  FaAlipay: BadgeDollarSign,
  RiAlipayFill: BadgeDollarSign,
  TbBrandAlipay: BadgeDollarSign,
  SiWechat: Smartphone,
  SiWeixin: Smartphone,
  FaWeixin: Smartphone,
  RiWechatPayFill: Smartphone,
  TbBrandWechat: Smartphone,
  SiStripe: CreditCard,
  FaCcStripe: CreditCard,
  FaCcVisa: CreditCard,
  FaCcMastercard: CreditCard,
  FaCcAmex: CreditCard,
  FaPaypal: WalletCards,
  SiPaypal: WalletCards,
  FaBitcoin: Bitcoin,
  SiBitcoin: Bitcoin,
  SiEthereum: Coins,
  FaEthereum: Coins,
  MdQrCode2: QrCode,
  MdQrCode: QrCode,
  MdPayments: Banknote,
  MdAccountBalance: Landmark,
  MdCreditCard: CreditCard,
  FiCreditCard: CreditCard,
  BiCreditCard: CreditCard,
  CiCreditCard1: CreditCard,
  IoCardOutline: CreditCard,
  RiBankCardLine: CreditCard,
  TbCreditCard: CreditCard,
  LuCreditCard: CreditCard,
}

const FALLBACK_RULES: Array<[RegExp, LucideIcon]> = [
  [/Alipay|AliPay/i, BadgeDollarSign],
  [/Weixin|WeChat|Wechat/i, Smartphone],
  [/Qr|Scan/i, QrCode],
  [/Bank|Landmark|Transfer/i, Landmark],
  [/Bitcoin|Crypto|Ethereum|Coin/i, Coins],
  [/Wallet|Paypal|PayPal/i, WalletCards],
  [/Cash|Money|Dollar|Payment|Pay$/i, CircleDollarSign],
  [/Card|Visa|Master|Amex|Stripe|Credit/i, CreditCard],
]

function resolveIcon(name: string | null | undefined): LucideIcon | null {
  const trimmed = name?.trim()
  if (!trimmed || !/^[A-Z][A-Za-z0-9]*$/.test(trimmed)) return null
  if (EXACT_ICONS[trimmed]) return EXACT_ICONS[trimmed]
  const match = FALLBACK_RULES.find(([pattern]) => pattern.test(trimmed))
  return match ? match[1] : null
}

type ReactIconByNameProps = Omit<SVGProps<SVGSVGElement>, 'name'> & {
  name?: string | null
  size?: number | string
  title?: string
}

export function ReactIconByName({
  name,
  title,
  ...props
}: ReactIconByNameProps) {
  const Icon = resolveIcon(name)
  if (!Icon) return null
  return (
    <Icon aria-hidden={title ? undefined : true} aria-label={title} {...props}>
      {title ? <title>{title}</title> : null}
    </Icon>
  )
}