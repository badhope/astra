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
import { zodResolver } from '@hookform/resolvers/zod'
import { Link } from '@tanstack/react-router'
import { AlertCircle, Loader2, LogIn, KeyRound } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import type { z } from 'zod'

import { Dialog } from '@/components/dialog'
import { PasswordInput } from '@/components/password-input'
import { Turnstile } from '@/components/turnstile'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ldapLogin, login, wechatLoginByCode } from '@/features/auth/api'
import { LegalConsent } from '@/features/auth/components/legal-consent'
import { OAuthProviders } from '@/features/auth/components/oauth-providers'
import { loginFormSchema } from '@/features/auth/constants'
import { useAuthRedirect } from '@/features/auth/hooks/use-auth-redirect'
import { useTurnstile } from '@/features/auth/hooks/use-turnstile'
import { beginPasskeyLogin, finishPasskeyLogin } from '@/features/auth/passkey'
import {
  requestPasskeyAssertion,
  rememberPasskeyRPID,
  type PasskeyDomains,
} from '@/features/auth/passkey/assertion'
import { PasskeyDomainSelector } from '@/features/auth/passkey/components/passkey-domain-selector'
import type { AuthFormProps } from '@/features/auth/types'
import { useStatus } from '@/hooks/use-status'
import { handleServerError } from '@/lib/handle-server-error'
import { isPasskeySupported as detectPasskeySupport } from '@/lib/passkey'
import { AuthOperationError } from '@/lib/secure-verification'
import {
  createServerError,
  getServerErrorMessage,
  getServerErrorSources,
} from '@/lib/server-error-message'
import { cn } from '@/lib/utils'


type LoginFormError = {
  message: string
  link?: { to: string; label: string }
}

function describeLoginError(error: unknown, fallback: string): LoginFormError {
  let code = ''
  let status: number | undefined
  for (const source of getServerErrorSources(error)) {
    if (!code && typeof source['code'] === 'string') code = source['code']
    const response = source['response']
    if (response && typeof response === 'object') {
      const responseStatus = (response as { status?: unknown }).status
      if (typeof responseStatus === 'number') status = responseStatus
    }
    if (typeof source['status'] === 'number') status = source['status']
  }
  if (code === 'AUTH_SESSION_LIMIT') {
    return {
      message:
        '这个账号的活跃登录会话已经达到上限，暂时无法新开登录。请先重置密码退出全部设备，再回来登录。',
      link: { to: '/forgot-password', label: '去重置密码并退出全部设备' },
    }
  }
  if (code === 'AUTH_SESSION_ISSUANCE_LIMIT') {
    return {
      message:
        '短时间内创建了过多登录会话，请稍等一会儿再试；如果着急登录，可以先重置密码退出全部会话。',
      link: { to: '/forgot-password', label: '去重置密码并退出全部设备' },
    }
  }
  const message = getServerErrorMessage(error, fallback)
  if (/用户名或密码错误|Username or password is incorrect/i.test(message)) {
    return {
      message:
        '用户名/邮箱或密码不正确。请检查大小写与空格；管理员账号请填写完整登录邮箱（不是昵称），忘记密码可点下方链接重置。',
      link: { to: '/forgot-password', label: '忘记密码？' },
    }
  }
  if (status === 429 && !message) {
    return { message: '尝试次数过多，请稍等几分钟后再试。' }
  }
  if (!message || /^Login failed$/i.test(message)) {
    return { message: '登录失败，请检查账号和密码后重试。' }
  }
  return { message }
}

export function UserAuthForm({
  className,
  redirectTo,
  ...props
}: AuthFormProps) {
  const { t } = useTranslation()
  const [isLoading, setIsLoading] = useState(false)
  const [ldapMode, setLdapMode] = useState(false)
  const [wechatCode, setWeChatCode] = useState('')
  const [agreedToLegal, setAgreedToLegal] = useState(false)
  const [formError, setFormError] = useState<LoginFormError | null>(null)
  const [passkeySupported, setPasskeySupported] = useState(false)
  const [isPasskeyLoading, setIsPasskeyLoading] = useState(false)
  const [passkeyDomains, setPasskeyDomains] = useState<PasskeyDomains | null>(
    null
  )
  const [passkeyRPID, setPasskeyRPID] = useState<string>()
  const passkeyOperation = useRef<AbortController | null>(null)
  useEffect(() => () => passkeyOperation.current?.abort(), [])
  const [isWeChatDialogOpen, setIsWeChatDialogOpen] = useState(false)
  const [isWeChatSubmitting, setIsWeChatSubmitting] = useState(false)
  const [turnstileWidgetKey, setTurnstileWidgetKey] = useState(0)
  const legalConsentErrorMessage = t('Please agree to the legal terms first')
  const loginFailedMessage = t('Login failed')

  const { status } = useStatus()
  const passkeyLoginEnabled = Boolean(
    status?.passkey_login ?? status?.data?.passkey_login
  )
  const passwordLoginEnabled =
    (status?.password_login_enabled ??
      status?.data?.password_login_enabled ??
      true) !== false
  const ldapEnabled =
    (status?.ldap_enabled ?? status?.data?.ldap_enabled ?? false) === true
  const ldapDisplayName =
    (status?.ldap_display_name ??
      status?.data?.ldap_display_name ??
      'LDAP') ||
    'LDAP'
  const passwordLoginEncryptionEnabled =
    (status?.password_login_encryption_enabled ??
      status?.data?.password_login_encryption_enabled ??
      false) === true
  const {
    isTurnstileEnabled,
    turnstileSiteKey,
    turnstileToken,
    setTurnstileToken,
    validateTurnstile,
  } = useTurnstile()
  const { handleLoginResult } = useAuthRedirect()

  const hasUserAgreement = Boolean(status?.user_agreement_enabled)
  const hasPrivacyPolicy = Boolean(status?.privacy_policy_enabled)
  const requiresLegalConsent = hasUserAgreement || hasPrivacyPolicy
  const passkeyButtonDisabled =
    isPasskeyLoading ||
    !passkeySupported ||
    (requiresLegalConsent && !agreedToLegal)
  const hasWeChatLogin = Boolean(status?.wechat_login)
  const hasOAuthLogin = Boolean(
    status?.github_oauth ||
    status?.discord_oauth ||
    status?.oidc_enabled ||
    status?.saml_enabled ||
    status?.linuxdo_oauth ||
    status?.telegram_oauth ||
    (status?.custom_oauth_providers?.length ?? 0) > 0
  )
  const hasAlternativeLogin =
    passkeyLoginEnabled || hasWeChatLogin || hasOAuthLogin

  useEffect(() => {
    if (requiresLegalConsent) {
      setAgreedToLegal(false)
    } else {
      setAgreedToLegal(true)
    }
  }, [requiresLegalConsent])

  useEffect(() => {
    detectPasskeySupport()
      .then(setPasskeySupported)
      .catch(() => setPasskeySupported(false))
  }, [])

  const form = useForm<z.infer<typeof loginFormSchema>>({
    resolver: zodResolver(loginFormSchema),
    defaultValues: {
      username: '',
      password: '',
    },
  })

  const wechatQrCodeUrl = useMemo(() => {
    return (
      status?.wechat_qrcode ||
      status?.wechat_qr_code ||
      status?.wechat_qrcode_image_url ||
      status?.wechat_qr_code_image_url ||
      status?.wechat_account_qrcode_image_url ||
      status?.WeChatAccountQRCodeImageURL ||
      status?.data?.wechat_qrcode ||
      status?.data?.WeChatAccountQRCodeImageURL ||
      ''
    )
  }, [status])

  async function onSubmit(data: z.infer<typeof loginFormSchema>) {
    if (requiresLegalConsent && !agreedToLegal) {
      setFormError({
        message: '请先勾选“我已阅读并同意 用户协议 和 隐私政策”再登录。',
      })
      return
    }

    const usingLdap = ldapEnabled && ldapMode
    if (!usingLdap && !validateTurnstile()) return

    const submittedTurnstileToken = turnstileToken
    if (isTurnstileEnabled && !usingLdap) {
      setTurnstileToken('')
      setTurnstileWidgetKey((current) => current + 1)
    }

    setFormError(null)
    setIsLoading(true)
    try {
      const res = usingLdap
        ? await ldapLogin({
            username: data.username,
            password: data.password,
          })
        : await login({
            username: data.username,
            password: data.password,
            turnstile: submittedTurnstileToken,
            passwordEncryptionEnabled: passwordLoginEncryptionEnabled,
          })

      if (res.success) {
        form.setValue('password', '')
        if (await handleLoginResult(res.data, redirectTo)) {
          toast.success(t('Welcome back!'))
        }
      } else {
        setFormError(
          describeLoginError(
            createServerError(res, loginFailedMessage),
            loginFailedMessage
          )
        )
      }
    } catch (error: unknown) {
      setFormError(
        describeLoginError(
          AuthOperationError.from(error, loginFailedMessage),
          loginFailedMessage
        )
      )
    } finally {
      setIsLoading(false)
    }
  }

  const handleOpenWeChatDialog = () => {
    if (requiresLegalConsent && !agreedToLegal) {
      toast.error(legalConsentErrorMessage)
      return
    }

    setIsWeChatDialogOpen(true)
  }

  const handleWeChatDialogChange = (open: boolean) => {
    setIsWeChatDialogOpen(open)
    if (!open) {
      setWeChatCode('')
      setIsWeChatSubmitting(false)
    }
  }

  async function handleWeChatLogin() {
    if (!wechatCode.trim()) {
      toast.error(t('Please enter the verification code'))
      return
    }

    setIsWeChatSubmitting(true)
    try {
      const res = await wechatLoginByCode(wechatCode)
      if (res?.success) {
        handleWeChatDialogChange(false)
        if (await handleLoginResult(res.data, redirectTo)) {
          toast.success(t('Signed in via WeChat'))
        }
      } else {
        handleServerError(createServerError(res, loginFailedMessage))
      }
    } catch (error: unknown) {
      handleServerError(
        new AuthOperationError(loginFailedMessage, undefined, { cause: error })
      )
    } finally {
      setIsWeChatSubmitting(false)
    }
  }

  async function handlePasskeyLogin() {
    if (requiresLegalConsent && !agreedToLegal) {
      toast.error(legalConsentErrorMessage)
      return
    }

    if (!passkeySupported) {
      toast.error(t('Passkey is not supported on this device'))
      return
    }

    if (!navigator?.credentials) {
      toast.error(t('Passkey is not available in this browser'))
      return
    }

    if (passkeyOperation.current) return
    const controller = new AbortController()
    passkeyOperation.current = controller
    setIsPasskeyLoading(true)
    try {
      const passkey = await requestPasskeyAssertion(
        (rpID) => beginPasskeyLogin(rpID, controller.signal),
        controller.signal,
        { rpID: passkeyRPID, onDomains: setPasskeyDomains }
      )
      const finish = await finishPasskeyLogin(
        passkey.flowToken,
        passkey.assertion,
        controller.signal
      )
      controller.signal.throwIfAborted()
      if (!finish.success) {
        throw createServerError(finish, t('Failed to complete Passkey login'))
      }

      rememberPasskeyRPID(passkey.rpID)
      if (await handleLoginResult(finish.data, redirectTo)) {
        toast.success(t('Signed in with Passkey'))
      }
    } catch (error: unknown) {
      if (controller.signal.aborted) return
      if (error instanceof DOMException && error.name === 'NotAllowedError') {
        toast.info(t('Passkey login was cancelled or timed out'))
      } else if (error instanceof Error) {
        handleServerError(AuthOperationError.from(error))
      } else {
        handleServerError(
          AuthOperationError.from(error, t('Passkey login failed'))
        )
      }
    } finally {
      if (passkeyOperation.current === controller) {
        passkeyOperation.current = null
      }
      setIsPasskeyLoading(false)
    }
  }

  const alternativeLoginMethods = (
    <>
      {passkeyLoginEnabled && (
        <div className='mt-2 space-y-1'>
          <Button
            type='button'
            variant='outline'
            disabled={passkeyButtonDisabled}
            onClick={handlePasskeyLogin}
            className='h-11 w-full justify-center gap-2 rounded-lg'
          >
            {isPasskeyLoading ? (
              <Loader2 className='h-4 w-4 animate-spin' />
            ) : (
              <KeyRound className='h-4 w-4' />
            )}
            {t('Sign in with Passkey')}
          </Button>
          <PasskeyDomainSelector
            domains={passkeyDomains}
            value={passkeyRPID}
            onChange={setPasskeyRPID}
            disabled={passkeyButtonDisabled}
          />
          {!passkeySupported && (
            <p className='text-muted-foreground text-xs'>
              {t('Passkey is not supported on this device.')}
            </p>
          )}
        </div>
      )}

      {/* OAuth Providers */}
      <OAuthProviders
        status={status}
        redirectTo={redirectTo}
        disabled={isLoading || (requiresLegalConsent && !agreedToLegal)}
        onWeChatLogin={hasWeChatLogin ? handleOpenWeChatDialog : undefined}
        isWeChatLoading={isWeChatSubmitting}
      />
    </>
  )

  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit(onSubmit)}
        className={cn('grid gap-4', className)}
        {...props}
      >
        {hasAlternativeLogin && alternativeLoginMethods}

        {(passwordLoginEnabled || ldapEnabled) && (
          <>
            {ldapEnabled && (
              <div className='flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs'>
                <span className='text-muted-foreground truncate'>
                  {t('Directory sign-in')}: {ldapDisplayName}
                </span>
                {passwordLoginEnabled && (
                  <button
                    type='button'
                    className='text-primary shrink-0 font-medium underline-offset-2 hover:underline'
                    onClick={() => {
                      setLdapMode((current) => !current)
                      setFormError(null)
                    }}
                  >
                    {ldapMode
                      ? t('Back to password sign-in')
                      : t('Use {{name}} sign-in', { name: ldapDisplayName })}
                  </button>
                )}
              </div>
            )}

            {/* Username Field */}
            <FormField
              control={form.control}
              name='username'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    {ldapEnabled && ldapMode
                      ? t('Directory account')
                      : t('Username or Email')}
                  </FormLabel>
                  <FormControl>
                    <Input
                      placeholder={
                        ldapEnabled && ldapMode
                          ? t('Enter directory username')
                          : t('Enter your username or email')
                      }
                      {...field}
                      onChange={(event) => {
                        field.onChange(event)
                        if (formError) setFormError(null)
                      }}
                    />
                  </FormControl>
                  {!(ldapEnabled && ldapMode) && (
                    <p className='text-muted-foreground text-[11px] leading-relaxed'>
                      填写用户名或注册邮箱，不是显示名称/昵称。
                    </p>
                  )}
                  <FormMessage />
                </FormItem>
              )}
            />

            {/* Password Field */}
            <FormField
              control={form.control}
              name='password'
              render={({ field }) => (
                <FormItem className='relative'>
                  <FormLabel>
                    {ldapEnabled && ldapMode
                      ? t('Directory password')
                      : t('Password')}
                  </FormLabel>
                  <FormControl>
                    <PasswordInput
                      placeholder={
                        ldapEnabled && ldapMode
                          ? t('Enter directory password')
                          : t('Enter password')
                      }
                      {...field}
                      onChange={(event) => {
                        field.onChange(event)
                        if (formError) setFormError(null)
                      }}
                    />
                  </FormControl>
                  <FormMessage />
                  {!(ldapEnabled && ldapMode) && (
                    <Link
                      to='/forgot-password'
                      className='text-muted-foreground absolute end-0 -top-0.5 z-10 text-sm font-medium hover:opacity-75'
                    >
                      {t('Forgot password?')}
                    </Link>
                  )}
                </FormItem>
              )}
            />

            {formError && (
              <div
                role='alert'
                aria-live='assertive'
                className='astra-auth-alert'
              >
                <AlertCircle
                  className='mt-0.5 size-4 shrink-0'
                  aria-hidden='true'
                />
                <div className='min-w-0 space-y-1'>
                  <p>{formError.message}</p>
                  {formError.link && (
                    <Link
                      to={formError.link.to as never}
                      className='astra-auth-alert-link'
                    >
                      {formError.link.label} →
                    </Link>
                  )}
                </div>
              </div>
            )}

            {/* Submit Button */}
            <Button
              type='submit'
              className='mt-2 w-full justify-center gap-2'
              disabled={isLoading}
            >
              {isLoading ? <Loader2 className='animate-spin' /> : <LogIn />}
              {ldapEnabled && ldapMode
                ? t('Sign in with {{name}}', { name: ldapDisplayName })
                : t('Sign in')}
            </Button>

            {/* Turnstile */}
            {isTurnstileEnabled && !(ldapEnabled && ldapMode) && (
              <div className='mt-2'>
                <Turnstile
                  key={turnstileWidgetKey}
                  siteKey={turnstileSiteKey}
                  onVerify={setTurnstileToken}
                  onExpire={() => setTurnstileToken('')}
                />
              </div>
            )}
          </>
        )}

        <LegalConsent
          status={status}
          checked={agreedToLegal}
          onCheckedChange={setAgreedToLegal}
          className='mt-1'
        />

        {!hasAlternativeLogin && alternativeLoginMethods}
      </form>

      {hasWeChatLogin && (
        <Dialog
          open={isWeChatDialogOpen}
          onOpenChange={handleWeChatDialogChange}
          title={t('WeChat sign in')}
          description={t(
            'Scan the QR code to follow the official account and reply with “验证码” to receive your verification code.'
          )}
          contentClassName='max-w-sm'
          headerClassName='text-left'
          contentHeight='auto'
          bodyClassName='space-y-4'
          footer={
            <>
              <Button
                type='button'
                variant='outline'
                onClick={() => handleWeChatDialogChange(false)}
                disabled={isWeChatSubmitting}
              >
                {t('Cancel')}
              </Button>
              <Button
                type='button'
                onClick={handleWeChatLogin}
                disabled={
                  isWeChatSubmitting ||
                  !wechatCode.trim() ||
                  (requiresLegalConsent && !agreedToLegal)
                }
                className='gap-2'
              >
                {isWeChatSubmitting ? (
                  <Loader2 className='h-4 w-4 animate-spin' />
                ) : null}
                {t('Confirm')}
              </Button>
            </>
          }
        >
          {wechatQrCodeUrl ? (
            <div className='flex justify-center'>
              <img
                src={wechatQrCodeUrl}
                alt={t('WeChat login QR code')}
                className='h-40 w-40 rounded-md border object-contain'
              />
            </div>
          ) : (
            <p className='text-muted-foreground text-sm'>
              {t('QR code is not configured. Please contact support.')}
            </p>
          )}
          <div className='grid gap-2'>
            <Label htmlFor='wechat-code'>{t('Verification code')}</Label>
            <Input
              id='wechat-code'
              placeholder={t('Enter the verification code')}
              value={wechatCode}
              onChange={(event) => setWeChatCode(event.target.value)}
              autoComplete='one-time-code'
            />
          </div>
        </Dialog>
      )}
    </Form>
  )
}
