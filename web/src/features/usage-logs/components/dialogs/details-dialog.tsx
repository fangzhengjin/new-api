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
import { ArrowDown01Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import type { TFunction } from 'i18next'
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
  Copy,
  Check,
  Route,
  Settings2,
  AlertTriangle,
  Headphones,
  Monitor,
  Cloud,
  Globe,
  ShieldCheck,
  UserCog,
  Info,
  LogIn,
  Workflow,
} from 'lucide-react'
import { useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { StatusBadge, type StatusBadgeProps } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Label } from '@/components/ui/label'
import { DynamicPricingBreakdown } from '@/features/pricing/components/dynamic-pricing-breakdown'
import { usePricingData } from '@/features/pricing/hooks/use-pricing-data'
import { BILLING_PRICING_VARS } from '@/features/pricing/lib/billing-expr'
import { compileBillingExpression } from '@/features/pricing/lib/billing-expression/parser'
import {
  getCachePriceLabels,
  getCachePricingMode,
} from '@/features/pricing/lib/cache-pricing'
import { pluginUsageSchema } from '@/features/pricing/lib/plugin-pricing'
import { PolicyDecisionRecord } from '@/features/system-settings/request-policies/decision-record'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { formatBillingCurrencyFromUSD } from '@/lib/currency'
import { formatLogQuota, formatTokens, formatUseTime } from '@/lib/format'
import { translateServerText } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'

import { AuditDetailFields } from '../../audit/components/audit-detail-fields'
import type { UsageLog } from '../../data/schema'
import {
  parseLogOther,
  getLogTokenSummary,
  getRetryTargetChain,
  getParamOverrideActionLabel,
  parseAuditLine,
  decodeBillingExprB64,
  getTieredBillingSummary,
  hasAnyCacheTokens,
  isViolationFeeLog,
  getFirstResponseTimeColor,
  getResponseTimeColor,
  getReasoningEffortDisplay,
  getReasoningEffortVariant,
  logTokenName,
  renderAuditContent,
  renderLogContent,
} from '../../lib/format'
import { buildQuotaAuditOperation } from '../../lib/quota-audit-operation'
import {
  getLogTypeConfig,
  isDisplayableLogType,
  isPerCallBilling,
  isTimingLogType,
} from '../../lib/utils'
import { USAGE_BILLING_PATH, type LogOtherData } from '../../types'
import { ResponseModelDetails } from '../model-badge'
import { PluginAuthorLink } from '../plugin-author-link'
import {
  RequestPluginAdminSteps,
  RequestPluginRecord,
} from '../request-plugin-record'
import { DetailRow, DetailSection } from './log-detail-layout'

// Maps a channel-update changed-field token (as recorded by the backend audit)
// to its i18n label key for display in the audit details.
const CHANNEL_FIELD_LABELS: Record<string, string> = {
  status: 'Status',
  models: 'Models',
  group: 'Group',
  type: 'Type',
  base_url: 'Base URL',
  key: 'Key',
}

function timingTextColorClass(
  variant: 'success' | 'warning' | 'danger'
): string {
  if (variant === 'success') return 'text-emerald-600'
  if (variant === 'warning') return 'text-amber-600'
  return 'text-rose-600'
}

function RequestHeaderTransition(props: {
  name: string
  incoming: string
  outgoing?: string
  hasOutgoing: boolean
}) {
  const { t } = useTranslation()
  const [expanded, setExpanded] = useState(false)
  const [expandable, setExpandable] = useState(false)
  const valuesRef = useRef<HTMLDivElement>(null)
  const incoming = props.incoming || t('Not set')
  const outgoing =
    props.outgoing ||
    (props.name === 'User-Agent'
      ? t('未显式设置，由传输层处理')
      : t('Not set'))
  const changed = props.hasOutgoing && props.incoming !== props.outgoing
  const accessibilityLabel = changed
    ? `${props.name}: ${incoming}, ${t('更改为')} ${outgoing}`
    : `${props.name}: ${incoming}`

  useLayoutEffect(() => {
    if (expanded || !valuesRef.current) return

    const values = valuesRef.current
    const measureOverflow = () => {
      const hasOverflow = [...values.querySelectorAll('code')].some(
        (value) => value.scrollHeight > value.clientHeight
      )
      setExpandable(hasOverflow)
    }

    measureOverflow()
    const observer = new ResizeObserver(measureOverflow)
    observer.observe(values)
    return () => observer.disconnect()
  }, [changed, expanded, incoming, outgoing])

  return (
    <div role='group' className='min-w-[30rem]' aria-label={accessibilityLabel}>
      <div
        ref={valuesRef}
        className='grid grid-cols-[7.5rem_minmax(0,1fr)_1rem_minmax(0,1fr)_1.75rem] items-start gap-x-2'
      >
        <span className='text-muted-foreground min-w-0 pt-0.5 text-xs font-medium wrap-break-word'>
          {props.name}
        </span>
        {changed ? (
          <>
            <code
              aria-hidden='true'
              className={cn(
                'min-w-0 font-mono text-xs leading-5 wrap-break-word',
                !expanded && 'line-clamp-2'
              )}
            >
              {incoming}
            </code>
            <span
              className='text-muted-foreground pt-0.5 text-center text-xs'
              aria-hidden='true'
            >
              →
            </span>
            <code
              aria-hidden='true'
              className={cn(
                'min-w-0 font-mono text-xs leading-5 wrap-break-word',
                !expanded && 'line-clamp-2'
              )}
            >
              {outgoing}
            </code>
          </>
        ) : (
          <code
            aria-hidden='true'
            className={cn(
              'col-span-3 min-w-0 font-mono text-xs leading-5 wrap-break-word',
              !expanded && 'line-clamp-2'
            )}
          >
            {incoming}
          </code>
        )}
        {expandable ? (
          <Button
            variant='ghost'
            size='icon-sm'
            className='self-start active:not-aria-[haspopup]:translate-y-0'
            aria-label={`${props.name}: ${t('Details')}`}
            aria-expanded={expanded}
            onClick={() => setExpanded((current) => !current)}
          >
            <HugeiconsIcon
              icon={ArrowDown01Icon}
              strokeWidth={2}
              aria-hidden='true'
              className={cn('transition-transform', expanded && 'rotate-180')}
            />
          </Button>
        ) : (
          <span aria-hidden='true' />
        )}
      </div>
    </div>
  )
}

function formatRatio(ratio: number | undefined): string {
  if (ratio == null) return '-'
  return ratio.toFixed(4)
}

function getUsageBillingPathLabel(
  t: TFunction,
  adminInfo: LogOtherData['admin_info']
): string {
  switch (adminInfo?.usage_billing_path) {
    case USAGE_BILLING_PATH.LOCAL:
      return t('Local Billing')
    case USAGE_BILLING_PATH.OPENAI:
      return t('Upstream Response (billing-usage-openai)')
    case USAGE_BILLING_PATH.OPENAI_ESTIMATED:
      return t('Upstream Response (billing-usage-openai-estimated)')
    case USAGE_BILLING_PATH.ANTHROPIC:
      return t('Upstream Response (billing-usage-anthropic)')
    case USAGE_BILLING_PATH.ANTHROPIC_ESTIMATED:
      return t('Upstream Response (billing-usage-anthropic-estimated)')
    case USAGE_BILLING_PATH.GEMINI:
      return t('Upstream Response (billing-usage-gemini)')
    case USAGE_BILLING_PATH.GEMINI_ESTIMATED:
      return t('Upstream Response (billing-usage-gemini-estimated)')
    case USAGE_BILLING_PATH.UPSTREAM:
      return t('Upstream Response')
    default:
      return adminInfo?.local_count_tokens
        ? t('Local Billing')
        : t('Upstream Response')
  }
}

function isUsageBillingPathLocal(
  adminInfo: LogOtherData['admin_info']
): boolean {
  if (adminInfo?.usage_billing_path) {
    return adminInfo.usage_billing_path === USAGE_BILLING_PATH.LOCAL
  }
  return adminInfo?.local_count_tokens === true
}

function quotaSaturationKindLabel(
  kind: 'overflow' | 'underflow' | 'nan',
  t: (key: string) => string
): string {
  if (kind === 'overflow') return t('Overflow')
  if (kind === 'underflow') return t('Underflow')
  return t('Invalid (NaN)')
}

function BillingBreakdown(props: {
  log: UsageLog
  other: LogOtherData
  isAdmin: boolean
}) {
  const { t } = useTranslation()
  const { log, other, isAdmin } = props
  const isPerCall = isPerCallBilling(other.model_price)
  const isClaude = other.claude === true
  // OpenAI 12-hour cache writes have their own price, listed like Claude's.
  const hasCacheWrite12h = (other.cache_creation_tokens_12h || 0) > 0
  const isTieredExpr = other.billing_mode === 'tiered_expr'
  const tieredSummary = getTieredBillingSummary(other, log.model_name)

  const rows: Array<{ label: string; value: string }> = []
  const priceOpts = { digitsLarge: 4, digitsSmall: 6, abbreviate: false }
  const fmtPrice = (usd: number) => formatBillingCurrencyFromUSD(usd, priceOpts)
  const baseInputUSD = other.model_ratio != null ? other.model_ratio * 2.0 : 0

  if (isTieredExpr) {
    rows.push({
      label: t('Billing Mode'),
      value: t('Dynamic Pricing'),
    })
    if (tieredSummary) {
      rows.push({
        label: t('Matched Tier'),
        value:
          tieredSummary.tier.label ||
          other.matched_tier ||
          t('No matching results'),
      })
      for (const entry of tieredSummary.priceEntries) {
        rows.push({
          label: t(entry.shortLabel),
          value: `${fmtPrice(entry.price)}/${entry.unit ? t(entry.unit) : 'M'}`,
        })
      }
    } else {
      rows.push({
        label: t('Matched Tier'),
        value: other.matched_tier || t('No matching results'),
      })
    }
  } else if (isPerCall) {
    rows.push({ label: t('Billing Mode'), value: t('Per-call') })
    if (other.model_price != null) {
      rows.push({
        label: t('Model Price'),
        value: fmtPrice(other.model_price),
      })
    }
  } else {
    rows.push({ label: t('Billing Mode'), value: t('Per-token') })
    if (other.model_ratio != null) {
      rows.push({
        label: t('Input'),
        value: `${fmtPrice(baseInputUSD)}/M`,
      })
    }
    if (other.completion_ratio != null && other.model_ratio != null) {
      rows.push({
        label: t('Output'),
        value: `${fmtPrice(baseInputUSD * other.completion_ratio)}/M`,
      })
    }
  }

  const userGR = other.user_group_ratio
  const isUserGR = userGR != null && Number.isFinite(userGR) && userGR !== -1
  const effectiveGR = isUserGR ? userGR : other.group_ratio
  if (effectiveGR != null && Number.isFinite(effectiveGR)) {
    rows.push({
      label: isUserGR ? t('User Exclusive Ratio') : t('Group Ratio'),
      value: `${formatRatio(effectiveGR)}x`,
    })
  }

  if (
    !isTieredExpr &&
    (isClaude || hasCacheWrite12h) &&
    hasAnyCacheTokens(other)
  ) {
    if (other.cache_ratio != null && other.cache_ratio !== 1) {
      rows.push({
        label: t('Cache Read'),
        value: `${fmtPrice(baseInputUSD * other.cache_ratio)}/M`,
      })
    }
    if (
      other.cache_creation_ratio != null &&
      other.cache_creation_ratio !== 1
    ) {
      rows.push({
        label: hasCacheWrite12h ? t('Cache Write (30m)') : t('Cache Write'),
        value: `${fmtPrice(baseInputUSD * other.cache_creation_ratio)}/M`,
      })
    }
    if (
      other.cache_creation_ratio_5m != null &&
      other.cache_creation_ratio_5m !== 0
    ) {
      rows.push({
        label: t('Cache Write (5m)'),
        value: `${fmtPrice(baseInputUSD * other.cache_creation_ratio_5m)}/M`,
      })
    }
    if (
      other.cache_creation_ratio_1h != null &&
      other.cache_creation_ratio_1h !== 0
    ) {
      rows.push({
        label: t('Cache Write (1h)'),
        value: `${fmtPrice(baseInputUSD * other.cache_creation_ratio_1h)}/M`,
      })
    }
    if (
      other.cache_creation_ratio_12h != null &&
      other.cache_creation_ratio_12h !== 0
    ) {
      rows.push({
        label: t('Cache Write (12h)'),
        value: `${fmtPrice(baseInputUSD * other.cache_creation_ratio_12h)}/M`,
      })
    }
  }

  if (!isTieredExpr) {
    if (other.audio_ratio != null && other.audio_ratio !== 1) {
      rows.push({
        label: t('Audio input'),
        value: `${fmtPrice(baseInputUSD * other.audio_ratio)}/M`,
      })
    }

    if (
      other.audio_completion_ratio != null &&
      other.audio_completion_ratio !== 1
    ) {
      rows.push({
        label: t('Audio output'),
        value: `${fmtPrice(baseInputUSD * other.audio_completion_ratio)}/M`,
      })
    }

    if (other.image_ratio != null && other.image_ratio !== 1) {
      rows.push({
        label: t('Image input'),
        value: `${fmtPrice(baseInputUSD * other.image_ratio)}/M`,
      })
    }
  }

  if (other.web_search && other.web_search_call_count) {
    rows.push({
      label: t('Web Search'),
      value: `${other.web_search_call_count}x${other.web_search_price ? ` (${fmtPrice(other.web_search_price)})` : ''}`,
    })
  }

  if (other.file_search && other.file_search_call_count) {
    rows.push({
      label: t('File Search'),
      value: `${other.file_search_call_count}x${other.file_search_price ? ` (${fmtPrice(other.file_search_price)})` : ''}`,
    })
  }

  if (other.image_generation_call && other.image_generation_call_price) {
    rows.push({
      label: t('Image Generation'),
      value: fmtPrice(other.image_generation_call_price),
    })
  }

  if (other.audio_input_seperate_price && other.audio_input_price) {
    rows.push({
      label: t('Audio Input Price'),
      value: fmtPrice(other.audio_input_price),
    })
  }

  if (isAdmin && other.admin_info) {
    const admin = other.admin_info
    if (admin.task_price_source) {
      const sources = {
        plugin: admin.task_plugin?.name || t('Task Plugin'),
        model: t('Shared price'),
        per_call: t('Per request'),
        ratio: t('Ratio'),
      }
      rows.push({
        label: t('Price source'),
        value: [sources[admin.task_price_source], admin.task_price_model]
          .filter(Boolean)
          .join(' · '),
      })
    }
    if (other.is_task && admin.task_plugin) {
      rows.push({ label: t('Usage source'), value: t('Task Plugin') })
    } else if (!other.is_task || admin.usage_billing_path) {
      rows.push({
        label: t('Usage source'),
        value: getUsageBillingPathLabel(t, admin),
      })
    }
  }

  const usageFacts =
    other.usage_facts != null &&
    typeof other.usage_facts === 'object' &&
    !Array.isArray(other.usage_facts)
      ? Object.entries(other.usage_facts)
      : []

  return (
    <DetailSection label={t('Billing Details')}>
      {rows.map((row) => (
        <DetailRow key={row.label} label={row.label} value={row.value} mono />
      ))}
      {usageFacts.length > 0 && (
        <>
          <Label className='text-xs font-semibold'>
            {t('Usage parameters')}
          </Label>
          {usageFacts.map(([key, value]) => (
            <DetailRow
              key={`usage-fact-${key}`}
              label={key}
              value={String(value)}
              mono
            />
          ))}
        </>
      )}
      <DetailRow
        label={t('Total Cost')}
        value={formatLogQuota(log.quota)}
        mono
      />
    </DetailSection>
  )
}

export function TokenBreakdown(props: { log: UsageLog; other: LogOtherData }) {
  const { t } = useTranslation()
  const { log, other } = props

  const tokenSummary = getLogTokenSummary(log, other)
  const hasTokens = tokenSummary.inputTotal > 0 || tokenSummary.outputTotal > 0

  if (!hasTokens) return null

  const compiled = compileBillingExpression(
    decodeBillingExprB64(other.expr_b64)
  )
  const cacheMode = getCachePricingMode(
    compiled.status === 'ready' ? compiled.variables : [],
    log.model_name
  )

  const inputMetrics = tokenSummary.inputBreakdownValid
    ? [
        [t('未缓存输入'), tokenSummary.uncachedInput],
        [t('Cache Read'), tokenSummary.cacheRead],
        [t('Cache Write'), tokenSummary.cacheWrite],
      ]
    : [[t('已记录的缓存'), tokenSummary.cacheTotal]]
  const cacheWriteTtlMetrics = [
    [t('5 minutes'), tokenSummary.cacheWrite5m],
    [t('30 分钟'), tokenSummary.cacheWrite30m],
    [t('1 hour'), tokenSummary.cacheWrite1h],
    [t('12 小时'), tokenSummary.cacheWrite12h],
    [t('Unknown'), tokenSummary.cacheWriteUnclassified],
  ]

  return (
    <DetailSection label={t('Token Breakdown')}>
      <div className='-m-2.5 max-sm:-m-2'>
        <dl className='flex items-baseline justify-between gap-4 px-3 py-2'>
          <dt className='text-muted-foreground text-xs'>
            {t('总输入 Token')}
          </dt>
          <dd className='text-sm font-semibold tabular-nums'>
            {tokenSummary.inputTotal.toLocaleString()}
          </dd>
        </dl>

        <div className='bg-muted/40 border-y px-3 py-2.5'>
          <div className='text-muted-foreground mb-2 text-xs font-medium'>
            {t('输入构成')}
          </div>
          <dl
            aria-label={t('输入构成')}
            className={cn(
              'divide-border grid grid-cols-1 divide-y',
              tokenSummary.inputBreakdownValid &&
                'sm:grid-cols-3 sm:divide-x sm:divide-y-0'
            )}
          >
            {inputMetrics.map(([label, value]) => (
              <div
                key={label}
                className={cn(
                  'flex items-baseline justify-between gap-3 py-2 first:pt-0 last:pb-0',
                  tokenSummary.inputBreakdownValid &&
                    'sm:block sm:px-3 sm:py-0 sm:first:pl-0 sm:last:pr-0'
                )}
              >
                <dt className='text-muted-foreground text-xs'>{label}</dt>
                <dd
                  className={cn(
                    'text-xs font-semibold tabular-nums',
                    tokenSummary.inputBreakdownValid && 'sm:mt-1'
                  )}
                >
                  {value.toLocaleString()}
                </dd>
              </div>
            ))}
          </dl>

          {tokenSummary.inputBreakdownValid ? (
            <div className='border-border/70 mt-3 grid grid-cols-1 gap-2 border-t pt-3 sm:grid-cols-[minmax(7.5rem,1fr)_minmax(0,2fr)] sm:items-baseline sm:gap-4'>
              <span className='text-muted-foreground text-xs font-medium'>
                {t('缓存写入时效')}
              </span>
              <dl
                aria-label={t('缓存写入时效')}
                className='grid grid-cols-1 gap-2 sm:grid-cols-3 sm:gap-4'
              >
                {cacheWriteTtlMetrics.map(([label, value]) => (
                  <div
                    key={label}
                    className='flex items-baseline justify-between gap-2'
                  >
                    <dt className='text-muted-foreground text-xs'>{label}</dt>
                    <dd className='text-xs font-semibold tabular-nums'>
                      {value.toLocaleString()}
                    </dd>
                  </div>
                ))}
              </dl>
            </div>
          ) : null}
        </div>

        <div className='space-y-2 px-3 py-2'>
          <dl className='flex items-baseline justify-between gap-4'>
            <dt className='text-muted-foreground text-xs'>
              {t('Output Tokens')}
            </dt>
            <dd className='text-sm font-semibold tabular-nums'>
              {tokenSummary.outputTotal.toLocaleString()}
            </dd>
          </dl>
          {other.image && other.image_output ? (
            <dl className='flex items-baseline justify-between gap-4'>
              <dt className='text-muted-foreground text-xs'>
                {t('Image Tokens')}
              </dt>
              <dd className='text-xs tabular-nums'>
                {other.image_output.toLocaleString()}
              </dd>
            </dl>
          ) : null}
          {other.image_cache_tokens !== undefined ? (
            <dl className='flex items-baseline justify-between gap-4'>
              <dt className='text-muted-foreground text-xs'>
                {t('Image Cache')}
              </dt>
              <dd className='text-xs tabular-nums'>
                {other.image_cache_tokens.toLocaleString()}
              </dd>
            </dl>
          ) : null}
          {other.billing_tokens && (
            <div
              role='group'
              aria-label={t('Billable token breakdown')}
              className='space-y-2 border-t pt-2'
            >
              <Label className='text-xs font-semibold'>
                {t('Billable token breakdown')}
              </Label>
              {BILLING_PRICING_VARS.map((variable) => {
                const count = other.billing_tokens?.[variable.key]
                if (count === undefined || !Number.isFinite(count)) return null
                return (
                  <DetailRow
                    key={variable.key}
                    label={t(getCachePriceLabels(variable, cacheMode).shortLabel)}
                    value={count.toLocaleString()}
                    mono
                  />
                )
              })}
            </div>
          )}
        </div>
      </div>
    </DetailSection>
  )
}

interface DetailsDialogProps {
  log: UsageLog
  isAdmin: boolean
  isRoot: boolean
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function DetailsDialog(props: DetailsDialogProps) {
  const { t } = useTranslation()
  const [requestHeadersExpanded, setRequestHeadersExpanded] = useState(false)
  const { copiedText, copyToClipboard } = useCopyToClipboard({ notify: false })
  const other = parseLogOther(props.log.other)
  const typeConfig = getLogTypeConfig(props.log.type, other)

  const isViolation = isViolationFeeLog(other)
  const isRefund = props.log.type === 6
  const isConsume = props.log.type === 2
  const isTopup = props.log.type === 1
  const isManage = props.log.type === 3
  const isRequestLog = isDisplayableLogType(props.log.type)
  const isSubscription = other?.billing_source === 'subscription'
  const isTieredBilling =
    isConsume &&
    !isViolation &&
    other?.billing_mode === 'tiered_expr' &&
    !!other?.expr_b64
  const pricingData = usePricingData(props.open && isTieredBilling)
  const billingUsageSchema = pluginUsageSchema(
    pricingData.models.find(
      (model) => model.model_name === props.log.model_name
    ),
    other?.admin_info?.task_plugin?.key
  )
  const hasAudioTokens = other?.ws || other?.audio
  const showTiming = isTimingLogType(props.log.type)
  const showAdminIp =
    !!props.log.ip && (showTiming || (props.isAdmin && isTopup))
  const adminInfo = other?.admin_info
  const topupAuditFields =
    isTopup && props.isAdmin && adminInfo
      ? ([
          adminInfo.payment_method && {
            label: t('Order Payment Method'),
            value: adminInfo.payment_method,
          },
          adminInfo.callback_payment_method && {
            label: t('Callback Payment Method'),
            value: adminInfo.callback_payment_method,
          },
          adminInfo.caller_ip && {
            label: t('Callback Caller IP'),
            value: adminInfo.caller_ip,
          },
          adminInfo.server_ip && {
            label: t('Server IP'),
            value: adminInfo.server_ip,
          },
          adminInfo.node_name && {
            label: t('Node Name'),
            value: adminInfo.node_name,
          },
          adminInfo.version && {
            label: t('System Version'),
            value: adminInfo.version,
          },
        ].filter(Boolean) as Array<{ label: string; value: string }>)
      : []
  const showLegacyTopupWarning = isTopup && props.isAdmin && !adminInfo
  const showTopupAuditSection =
    isTopup &&
    props.isAdmin &&
    (topupAuditFields.length > 0 || showLegacyTopupWarning)
  const manageOperator = (() => {
    if (!isManage || !props.isAdmin || !adminInfo) return null
    const username = adminInfo.admin_username
    const id = adminInfo.admin_id
    const hasUsername = username != null && String(username).trim() !== ''
    const hasId = id != null && String(id).trim() !== ''
    if (!hasUsername && !hasId) return null
    if (hasUsername && hasId) return `${username} (ID: ${id})`
    if (hasUsername) return String(username)
    return `ID: ${id}`
  })()
  const authMethodLabel = (() => {
    if (!isManage || !props.isAdmin || !adminInfo?.auth_method) return ''
    if (adminInfo.auth_method === 'access_token') return t('Access Token')
    if (adminInfo.auth_method === 'session') return t('Session')
    return String(adminInfo.auth_method)
  })()

  // Top-up, audit, and login logs share the language-independent descriptor.
  const quotaOperation = isTopup
    ? buildQuotaAuditOperation(
        other?.op?.action ?? '',
        other?.op?.params ?? {},
        true,
        t
      )
    : null
  const operationText = renderAuditContent(other, t)
  const details =
    (isTopup ? operationText : null) ??
    renderLogContent(other, t) ??
    props.log.content ??
    ''
  const auditRoute = isManage && props.isAdmin ? other?.audit_info : undefined
  // Channel update records which fields changed (stable field tokens); render
  // them with their localized labels for admins.
  const changedFieldTokens =
    isManage &&
    props.isAdmin &&
    Array.isArray(other?.op?.params?.changed_fields)
      ? (other.op.params.changed_fields as string[])
      : []
  const changedFieldsText = changedFieldTokens
    .map((field) => t(CHANNEL_FIELD_LABELS[field] ?? field))
    .join(', ')
  const showManageAuditSection =
    isManage && (operationText != null || auditRoute != null)

  // Login audit (type=7); visible to the log owner, not admin-only.
  const isLogin = props.log.type === 7
  const loginAuditFields = isLogin
    ? ([
        other?.login_method && {
          label: t('Login Method'),
          value: String(other.login_method),
        },
        props.log.ip && {
          label: t('IP Address'),
          value: props.log.ip,
        },
        other?.user_agent && {
          label: t('User Agent'),
          value: String(other.user_agent),
        },
      ].filter(Boolean) as Array<{ label: string; value: string }>)
    : []

  const conversionChain =
    other && Array.isArray(other.request_conversion)
      ? other.request_conversion.filter(Boolean)
      : []
  const conversionLabel =
    conversionChain.length <= 1
      ? t('Native format')
      : conversionChain.join(' -> ')
  const showConversion =
    props.isAdmin &&
    isRequestLog &&
    props.log.type !== 6 &&
    (other?.request_path || conversionChain.length > 0)

  const retryTargets = getRetryTargetChain(other?.admin_info, t('Key'))
  const requestHeadersAudit = props.isAdmin
    ? other?.admin_info?.request_headers
    : undefined
  const legacyUserAgentAudit = props.isAdmin
    ? other?.admin_info?.user_agent
    : undefined
  const incomingRequestHeaders =
    requestHeadersAudit?.incoming ??
    (legacyUserAgentAudit
      ? { 'User-Agent': legacyUserAgentAudit.client }
      : undefined)
  const outgoingRequestHeaders =
    requestHeadersAudit?.outgoing ??
    (legacyUserAgentAudit?.upstream_after_fallback != null
      ? { 'User-Agent': legacyUserAgentAudit.upstream_after_fallback }
      : undefined)
  const requestHeaderNames = [
    ...new Set([
      ...Object.keys(incomingRequestHeaders ?? {}),
      ...Object.keys(outgoingRequestHeaders ?? {}),
    ]),
  ]
    .filter((name) => name !== 'User-Agent')
    .sort()
  const hasUserAgentHeader =
    Object.hasOwn(incomingRequestHeaders ?? {}, 'User-Agent') ||
    Object.hasOwn(outgoingRequestHeaders ?? {}, 'User-Agent')
  const incomingOmittedRequestHeaders = Array.isArray(
    requestHeadersAudit?.omitted?.incoming
  )
    ? requestHeadersAudit.omitted.incoming
    : []
  const outgoingOmittedRequestHeaders = Array.isArray(
    requestHeadersAudit?.omitted?.outgoing
  )
    ? requestHeadersAudit.omitted.outgoing
    : []
  const omittedRequestHeaders = [
    ...incomingOmittedRequestHeaders.map((item) => ({
      ...item,
      direction: 'incoming' as const,
    })),
    ...outgoingOmittedRequestHeaders.map((item) => ({
      ...item,
      direction: 'outgoing' as const,
    })),
  ]
  const showRequestHeaders =
    incomingRequestHeaders != null ||
    outgoingRequestHeaders != null ||
    omittedRequestHeaders.length > 0
  const channelChain =
    retryTargets.length > 0 ? retryTargets.join(' → ') : undefined
  const reasoningEffort =
    isConsume || other?.reasoning_effort != null
      ? getReasoningEffortDisplay(other?.reasoning_effort)
      : null
  const showBillingPath =
    props.isAdmin &&
    isRequestLog &&
    !isConsume &&
    !isRefund &&
    other?.admin_info != null &&
    (other.admin_info.usage_billing_path != null ||
      typeof other.admin_info.local_count_tokens === 'boolean')
  const showContent =
    details !== '' && !((isManage || isLogin) && operationText != null)

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={
        <>
          {t('Log Details')}
          <StatusBadge
            label={t(typeConfig.label)}
            variant={typeConfig.color as StatusBadgeProps['variant']}
            size='sm'
            copyable={false}
          />
        </>
      }
      description={t('View the complete details for this log entry')}
      contentClassName='min-w-0 overflow-hidden max-sm:max-h-(--dialog-available-height) max-sm:w-[calc(100vw-1.5rem)] max-sm:max-w-[calc(100vw-1.5rem)] max-sm:p-4 sm:max-w-4xl lg:max-w-5xl'
      headerClassName='max-sm:gap-1'
      titleClassName='flex items-center gap-2 text-base'
      descriptionClassName='sr-only'
      contentHeight='min(72dvh, 720px)'
      bodyClassName='pr-2 sm:pr-4'
    >
      <div className='w-full max-w-full min-w-0 space-y-2.5 overflow-x-hidden py-1 sm:space-y-3'>
        {(other?.is_channel_test ||
          (props.log.token_id === 0 &&
            props.log.token_name === 'Model test')) && (
          <p role='note' className='bg-muted rounded-md px-3 py-2 text-sm'>
            {t('Channel test estimate. No account balance was deducted.')}
          </p>
        )}
        {/* Overview section - key identifiers */}
        <div className='min-w-0 space-y-1'>
          {props.log.request_id && (
            <DetailRow
              label={t('Request ID')}
              value={props.log.request_id}
              mono
            />
          )}
          {props.log.upstream_request_id && (
            <DetailRow
              label={t('Upstream Request ID')}
              value={props.log.upstream_request_id}
              mono
            />
          )}

          {isRequestLog && props.isAdmin && props.log.channel > 0 && (
            <DetailRow
              label={t('Channel')}
              value={
                <span>
                  {props.log.channel}
                  {props.log.channel_name && (
                    <span className='text-muted-foreground'>
                      {' '}
                      ({props.log.channel_name})
                    </span>
                  )}
                </span>
              }
              mono
            />
          )}

          {isRequestLog && channelChain && props.isAdmin && (
            <DetailRow label={t('Retry Chain')} value={channelChain} mono />
          )}

          {isRequestLog && props.log.token_name && (
            <DetailRow
              label={t('Token')}
              value={logTokenName(props.log, t)}
              mono
            />
          )}

          {isRequestLog && (props.log.group || other?.group) && (
            <DetailRow
              label={t('Group')}
              value={props.log.group || other?.group || ''}
              mono
            />
          )}

          {showAdminIp && (
            <DetailRow
              label={t('IP Address')}
              value={
                <span className='flex items-center gap-1'>
                  <Globe className='size-3 text-amber-500' aria-hidden='true' />
                  {props.log.ip}
                </span>
              }
              mono
            />
          )}

          {showTiming && props.log.use_time > 0 && (
            <DetailRow
              label={t('Response Time')}
              value={
                <span
                  className={cn(
                    'font-medium',
                    timingTextColorClass(
                      getResponseTimeColor(
                        props.log.use_time,
                        props.log.completion_tokens
                      )
                    )
                  )}
                >
                  {formatUseTime(props.log.use_time)}
                  {props.log.is_stream &&
                    other?.frt != null &&
                    other.frt > 0 && (
                      <span
                        className={cn(
                          'font-normal',
                          timingTextColorClass(
                            getFirstResponseTimeColor(other.frt / 1000)
                          )
                        )}
                      >
                        {' '}
                        (FRT: {formatUseTime(other.frt / 1000)})
                      </span>
                    )}
                </span>
              }
            />
          )}

          {reasoningEffort && (
            <DetailRow
              label={t('Reasoning Effort')}
              value={
                reasoningEffort.original !== undefined &&
                reasoningEffort.original !== reasoningEffort.final ? (
                  <span className='inline-flex items-center gap-1'>
                    <StatusBadge
                      label={reasoningEffort.original}
                      variant={getReasoningEffortVariant(
                        reasoningEffort.original
                      )}
                      size='sm'
                      copyable={false}
                    />
                    <span className='text-muted-foreground'>→</span>
                    <StatusBadge
                      label={reasoningEffort.final}
                      variant={getReasoningEffortVariant(reasoningEffort.final)}
                      size='sm'
                      copyable={false}
                    />
                  </span>
                ) : (
                  <StatusBadge
                    label={reasoningEffort.final}
                    variant={getReasoningEffortVariant(reasoningEffort.final)}
                    size='sm'
                    copyable={false}
                  />
                )
              }
            />
          )}
        </div>

        {/* Request conversion (admin only, not for refund) */}
        {showConversion && (
          <DetailSection label={t('Request Conversion')}>
            <div className='relative min-w-0'>
              <Button
                variant='ghost'
                size='sm'
                className='absolute top-0 right-0 h-5 w-5 p-0'
                onClick={() => copyToClipboard(conversionLabel)}
                title={t('Copy to clipboard')}
                aria-label={t('Copy to clipboard')}
              >
                {copiedText === conversionLabel ? (
                  <Check className='size-3 text-green-600' />
                ) : (
                  <Copy className='size-3' />
                )}
              </Button>
              <div className='min-w-0 space-y-1 pr-6'>
                {other?.request_path && (
                  <DetailRow
                    label={t('Path')}
                    value={other.request_path}
                    mono
                  />
                )}
                <div className='flex min-w-0 items-center gap-1.5 text-xs'>
                  <Route
                    className='text-muted-foreground size-3'
                    aria-hidden='true'
                  />
                  <span className='min-w-0 break-all sm:wrap-break-word'>
                    {conversionLabel}
                  </span>
                </div>
              </div>
            </div>
          </DetailSection>
        )}

        {/* Model mapping for logs without response observations */}
        {!other?.response_model &&
          other?.is_model_mapped &&
          other?.upstream_model_name && (
            <DetailSection label={t('Model Mapping')}>
              <DetailRow
                label={t('Request Model')}
                value={props.log.model_name}
                mono
              />
              <DetailRow
                label={t('Actual Model')}
                value={other.upstream_model_name}
                mono
              />
            </DetailSection>
          )}

        {/* Token breakdown (for consume/error types with token data) */}
        {isRequestLog && other && (
          <TokenBreakdown log={props.log} other={other} />
        )}

        {/* Request header audit (admin only) */}
        {showRequestHeaders && (
          <DetailSection label={t('请求头')}>
            {hasUserAgentHeader && (
              <div className='min-w-0 overflow-x-auto overflow-y-hidden'>
                <RequestHeaderTransition
                  name='User-Agent'
                  incoming={incomingRequestHeaders?.['User-Agent'] ?? ''}
                  outgoing={outgoingRequestHeaders?.['User-Agent']}
                  hasOutgoing={outgoingRequestHeaders != null}
                />
              </div>
            )}
            {requestHeaderNames.length > 0 && (
              <Collapsible
                className='min-w-0'
                open={requestHeadersExpanded}
                onOpenChange={setRequestHeadersExpanded}
              >
                <div className='flex justify-end'>
                  <CollapsibleTrigger className='text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex h-8 items-center rounded-sm px-2 text-xs underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none'>
                    {t(requestHeadersExpanded ? 'Collapse' : 'Expand')}
                  </CollapsibleTrigger>
                </div>
                <CollapsibleContent className='border-border mt-1 min-w-0 border-t pt-2'>
                  <div className='flex min-w-0 flex-col gap-2.5 overflow-x-auto overflow-y-hidden'>
                    {requestHeaderNames.map((name) => (
                      <RequestHeaderTransition
                        key={name}
                        name={name}
                        incoming={incomingRequestHeaders?.[name] ?? ''}
                        outgoing={outgoingRequestHeaders?.[name]}
                        hasOutgoing={outgoingRequestHeaders != null}
                      />
                    ))}
                  </div>
                </CollapsibleContent>
              </Collapsible>
            )}
            {omittedRequestHeaders.length > 0 && (
              <div className='border-border mt-2 space-y-1.5 border-t pt-2'>
                <p className='text-muted-foreground text-xs'>
                  {t('达到审计容量后，以下请求头未被记录')}
                </p>
                <ul className='space-y-1'>
                  {omittedRequestHeaders.map((item) => (
                    <li
                      key={`${item.direction}-${item.name}`}
                      className='flex min-w-0 flex-wrap items-baseline gap-x-2 text-xs'
                    >
                      <span className='text-muted-foreground'>
                        {item.direction === 'incoming'
                          ? t('传入')
                          : t('传出')}
                      </span>
                      <code className='min-w-0 wrap-break-word'>
                        {item.name}
                      </code>
                      <span className='text-muted-foreground tabular-nums'>
                        {t('{{count}} 字节', { count: item.byte_length })}
                      </span>
                    </li>
                  ))}
                </ul>
              </div>
            )}
          </DetailSection>
        )}

        {/* Quota saturation marker (admin only) */}
        {props.isAdmin && adminInfo?.request_policy?.length ? (
          <DetailSection
            label={t('Request policy decisions')}
            icon={<Route className='size-4' />}
          >
            <PolicyDecisionRecord events={adminInfo.request_policy} />
          </DetailSection>
        ) : null}
        {props.isAdmin && other?.admin_info?.quota_saturation && (
          <DetailSection
            icon={<AlertTriangle className='size-3.5' aria-hidden='true' />}
            label={t('Quota clamped')}
            variant='danger'
          >
            <p className='mb-1 text-xs wrap-break-word'>
              {t('Quota saturation protection triggered')}
            </p>
            <DetailRow
              label={t('Kind')}
              value={quotaSaturationKindLabel(
                other.admin_info.quota_saturation.kind,
                t
              )}
            />
            <DetailRow
              label={t('Original value')}
              value={String(other.admin_info.quota_saturation.original)}
              mono
            />
            <DetailRow
              label={t('Clamped to')}
              value={String(other.admin_info.quota_saturation.clamped)}
              mono
            />
            <DetailRow
              label={t('Operation')}
              value={other.admin_info.quota_saturation.op}
              mono
            />
          </DetailSection>
        )}

        {/* Reject reason (admin only) */}
        {props.isAdmin && adminInfo?.reject_reason && (
          <DetailSection
            icon={<AlertTriangle className='size-3.5' aria-hidden='true' />}
            label={t('Reject Reason')}
            variant='danger'
          >
            <p className='text-xs wrap-break-word'>{adminInfo.reject_reason}</p>
          </DetailSection>
        )}

        {/* Violation fee info */}
        {isConsume && isViolation && other && (
          <DetailSection
            icon={<AlertTriangle className='size-3.5' aria-hidden='true' />}
            label={t('Violation Fee')}
            variant='danger'
          >
            {other.violation_fee_code && (
              <DetailRow
                label={t('Violation Code')}
                value={other.violation_fee_code}
                mono
              />
            )}
            {other.violation_fee_marker && (
              <DetailRow
                label={t('Violation Marker')}
                value={other.violation_fee_marker}
              />
            )}
            <DetailRow
              label={t('Fee Amount')}
              value={formatLogQuota(other.fee_quota ?? props.log.quota)}
              mono
            />
          </DetailSection>
        )}

        {/* Refund details (type=6) */}
        {isRefund && other && (other.task_id || other.reason) && (
          <DetailSection label={t('Refund Details')}>
            {other.task_id && (
              <DetailRow label={t('Task ID')} value={other.task_id} mono />
            )}
            {other.reason && (
              <DetailRow
                label={t('Reason')}
                value={translateServerText(t, other.reason)}
              />
            )}
          </DetailSection>
        )}

        {props.isAdmin && adminInfo?.task_plugin ? (
          <DetailSection label={t('Task Plugin')}>
            <DetailRow
              label={t('Plugin key')}
              value={adminInfo.task_plugin.key}
              mono
            />
            <DetailRow label={t('Name')} value={adminInfo.task_plugin.name} />
            {adminInfo.task_plugin.version ? (
              <DetailRow
                label={t('Version')}
                value={adminInfo.task_plugin.version}
                mono
              />
            ) : null}
            {adminInfo.task_plugin.author ? (
              <DetailRow
                label={t('Plugin author')}
                value={
                  <PluginAuthorLink
                    author={adminInfo.task_plugin.author}
                    showUrl
                  />
                }
              />
            ) : null}
          </DetailSection>
        ) : null}

        {props.isAdmin && adminInfo?.request_plugins?.length ? (
          <DetailSection label={t('Request processing steps')}>
            <RequestPluginAdminSteps steps={adminInfo.request_plugins} />
          </DetailSection>
        ) : null}

        {props.isRoot && other?.root_info ? (
          <DetailSection label={t('Root Diagnostics')}>
            {other.root_info.task_plugin ? (
              <>
                <DetailRow
                  label={t('API Version')}
                  value={String(other.root_info.task_plugin.api_version)}
                  mono
                />
                <DetailRow
                  label={t('Plugin Generation')}
                  value={String(other.root_info.task_plugin.generation)}
                  mono
                />
              </>
            ) : null}
            {other.root_info.upstream_task_id ? (
              <DetailRow
                label={t('Upstream Task ID')}
                value={other.root_info.upstream_task_id}
                mono
              />
            ) : null}
            {other.root_info.node_name ? (
              <DetailRow
                label={t('Node Name')}
                value={other.root_info.node_name}
                mono
              />
            ) : null}
          </DetailSection>
        ) : null}

        {/* Top-up audit info (type=1, admin only) */}
        {showTopupAuditSection && (
          <DetailSection
            icon={<ShieldCheck className='size-3.5' aria-hidden='true' />}
            iconTone='success'
            label={t('Top-up Audit Info')}
          >
            {topupAuditFields.map((field) => (
              <DetailRow
                key={field.label}
                label={field.label}
                value={field.value}
                mono
              />
            ))}
            {showLegacyTopupWarning && (
              <div className='flex items-start gap-1.5 text-xs text-amber-600 dark:text-amber-400'>
                <Info className='mt-0.5 size-3.5 shrink-0' aria-hidden='true' />
                <span>
                  {t(
                    'This historical record predates audit-info tracking and cannot be backfilled. The current instance already records server IP, callback IP, payment method, and system version for new top-ups going forward.'
                  )}
                </span>
              </div>
            )}
          </DetailSection>
        )}

        {quotaOperation && (
          <DetailSection label={t('Quota adjustment details')}>
            <AuditDetailFields fields={quotaOperation.fields} />
          </DetailSection>
        )}

        {/* Manage operator (type=3, admin only) */}
        {manageOperator && (
          <DetailRow
            label={
              <span className='flex items-center gap-1.5'>
                <UserCog
                  className='text-muted-foreground size-3.5'
                  aria-hidden='true'
                />
                {t('Operator Admin')}
              </span>
            }
            value={manageOperator}
            mono
          />
        )}

        {/* Operation text is user-visible; operator and route fields stay admin-only. */}
        {showManageAuditSection && (
          <DetailSection
            icon={<ShieldCheck className='size-3.5' aria-hidden='true' />}
            iconTone='info'
            label={t('Operation Audit Info')}
          >
            {operationText != null && (
              <DetailRow label={t('Operation')} value={operationText} />
            )}
            {authMethodLabel !== '' && (
              <DetailRow
                label={t('Authentication Method')}
                value={authMethodLabel}
              />
            )}
            {changedFieldsText !== '' && (
              <DetailRow
                label={t('Changed Fields')}
                value={changedFieldsText}
              />
            )}
            {auditRoute?.method && auditRoute?.route && (
              <DetailRow
                label={t('Request')}
                value={`${auditRoute.method} ${auditRoute.route}`}
                mono
              />
            )}
            {auditRoute?.status != null && (
              <DetailRow
                label={t('Result')}
                value={
                  auditRoute.success
                    ? `${t('Success')} (${auditRoute.status})`
                    : `${t('Failed')} (${auditRoute.status})`
                }
                mono
              />
            )}
          </DetailSection>
        )}

        {/* Login audit info (type=7) */}
        {isLogin && loginAuditFields.length > 0 && (
          <DetailSection
            icon={<LogIn className='size-3.5' aria-hidden='true' />}
            iconTone='info'
            label={t('Login Info')}
          >
            {operationText != null && (
              <DetailRow label={t('Operation')} value={operationText} />
            )}
            {loginAuditFields.map((field) => (
              <DetailRow
                key={field.label}
                label={field.label}
                value={field.value}
                mono
              />
            ))}
          </DetailSection>
        )}

        {/* Audio/WebSocket token breakdown */}
        {hasAudioTokens && other && (
          <DetailSection
            icon={<Headphones className='size-3.5' aria-hidden='true' />}
            iconTone='chart-4'
            label={t('Audio Tokens')}
          >
            {other.audio_input != null && other.audio_input > 0 && (
              <DetailRow
                label={t('Audio Input')}
                value={formatTokens(other.audio_input)}
                mono
              />
            )}
            {other.audio_output != null && other.audio_output > 0 && (
              <DetailRow
                label={t('Audio Output')}
                value={formatTokens(other.audio_output)}
                mono
              />
            )}
            {other.text_input != null && other.text_input > 0 && (
              <DetailRow
                label={t('Text Input')}
                value={formatTokens(other.text_input)}
                mono
              />
            )}
            {other.text_output != null && other.text_output > 0 && (
              <DetailRow
                label={t('Text Output')}
                value={formatTokens(other.text_output)}
                mono
              />
            )}
          </DetailSection>
        )}

        {/* System prompt override */}
        {other?.is_system_prompt_overwritten && (
          <DetailRow
            label={t('System Prompt')}
            value={
              <StatusBadge
                label={t('Overwritten')}
                variant='orange'
                size='sm'
                copyable={false}
              />
            }
          />
        )}

        {other?.response_model && (
          <DetailSection label={t('Response Model')}>
            <ResponseModelDetails observation={other.response_model} />
          </DetailSection>
        )}

        {/* Billing breakdown (consume type) */}
        {isConsume && other && !isViolation && (
          <BillingBreakdown
            log={props.log}
            other={other}
            isAdmin={props.isAdmin}
          />
        )}

        {/* Tiered pricing breakdown (when billing_mode is tiered_expr) */}
        {isTieredBilling && other?.expr_b64 && (
          <DetailSection label={t('Dynamic Pricing')}>
            {other.image_count !== undefined && (
              <DetailRow
                label={t('Billable image count')}
                value={other.image_count}
              />
            )}
            <DynamicPricingBreakdown
              modelName={props.log.model_name}
              compact
              billingExpr={decodeBillingExprB64(other.expr_b64)}
              matchedTierLabel={other.matched_tier}
              matchedBillingUnit={other.billing_unit}
              matchedFixedPrice={other.fixed_price}
              requestRules={other.request_rules}
              hideCacheColumns={!hasAnyCacheTokens(other)}
              usageSchema={billingUsageSchema}
              usageFacts={other.usage_facts}
            />
          </DetailSection>
        )}

        {/* Admin billing mode indicator for non-consume */}
        {showBillingPath && other?.admin_info && (
          <DetailRow
            label={t('Usage source')}
            value={
              <span className='flex items-center gap-1'>
                {isUsageBillingPathLocal(other.admin_info) ? (
                  <Monitor className='size-3 text-blue-500' />
                ) : (
                  <Cloud className='size-3 text-emerald-500' />
                )}
                <span className='text-xs'>
                  {getUsageBillingPathLabel(t, other.admin_info)}
                </span>
              </span>
            }
          />
        )}

        {/* Stream status details */}
        {other?.stream_status && other.stream_status.status !== 'ok' && (
          <DetailSection label={t('Stream Status')}>
            <DetailRow
              label={t('Status')}
              value={
                <StatusBadge
                  label={other.stream_status.status || t('Error')}
                  variant='red'
                  size='sm'
                  copyable={false}
                />
              }
            />
            {other.stream_status.end_reason && (
              <DetailRow
                label={t('End Reason')}
                value={other.stream_status.end_reason}
              />
            )}
            {(other.stream_status.error_count ?? 0) > 0 && (
              <DetailRow
                label={t('Soft Errors')}
                value={String(other.stream_status.error_count)}
              />
            )}
            {other.stream_status.end_error && (
              <DetailRow
                label={t('End Error')}
                value={other.stream_status.end_error}
              />
            )}
            {Array.isArray(other.stream_status.errors) &&
              other.stream_status.errors.length > 0 && (
                <pre className='bg-background/60 mt-1 max-h-32 overflow-y-auto rounded border p-2 font-mono text-[11px] leading-relaxed wrap-break-word whitespace-pre-wrap'>
                  {other.stream_status.errors.join('\n')}
                </pre>
              )}
          </DetailSection>
        )}

        {/* Subscription billing details */}
        {isSubscription && other && (
          <DetailSection label={t('Subscription Billing')}>
            {other.subscription_plan_id && (
              <DetailRow
                label={t('Plan')}
                value={`#${other.subscription_plan_id} ${other.subscription_plan_title || ''}`.trim()}
              />
            )}
            {other.subscription_id && (
              <DetailRow
                label={t('Instance')}
                value={`#${other.subscription_id}`}
                mono
              />
            )}
            {other.subscription_pre_consumed != null && (
              <DetailRow
                label={t('Pre-consumed')}
                value={formatLogQuota(other.subscription_pre_consumed)}
                mono
              />
            )}
            {other.subscription_post_delta != null &&
              other.subscription_post_delta !== 0 && (
                <DetailRow
                  label={t('Post Delta')}
                  value={formatLogQuota(other.subscription_post_delta)}
                  mono
                />
              )}
            {other.subscription_consumed != null && (
              <DetailRow
                label={t('Final Consumed')}
                value={formatLogQuota(other.subscription_consumed)}
                mono
              />
            )}
            {other.subscription_remain != null && (
              <DetailRow
                label={t('Remaining')}
                value={`${formatLogQuota(other.subscription_remain)}${other.subscription_total != null ? ` / ${formatLogQuota(other.subscription_total)}` : ''}`}
                mono
              />
            )}
          </DetailSection>
        )}

        {other?.request_plugins?.length ? (
          <DetailSection
            icon={<Workflow className='size-3.5' aria-hidden='true' />}
            iconTone='chart-3'
            label={t('Request processing')}
          >
            <RequestPluginRecord
              items={other.request_plugins}
              loadIcons={props.isRoot}
            />
          </DetailSection>
        ) : null}

        {/* Param override */}
        {other?.po && Array.isArray(other.po) && other.po.length > 0 && (
          <DetailSection
            icon={<Settings2 className='size-3.5' aria-hidden='true' />}
            iconTone='chart-3'
            label={`${t('Param Override')} (${other.po.length})`}
          >
            {other.po.filter(Boolean).map((line) => {
              const parsed = parseAuditLine(line)
              if (!parsed) return null
              return (
                <div
                  key={`${parsed.action}-${parsed.content}`}
                  className='bg-background/60 flex min-w-0 flex-col gap-1.5 rounded border p-2 sm:flex-row sm:items-start sm:gap-2'
                >
                  <StatusBadge
                    variant='neutral'
                    label={getParamOverrideActionLabel(parsed.action, t)}
                    className='shrink-0 font-medium'
                    copyable={false}
                  />
                  <span className='min-w-0 font-mono text-[11px] leading-relaxed break-all sm:wrap-break-word'>
                    {parsed.content}
                  </span>
                </div>
              )
            })}
          </DetailSection>
        )}

        {/* Content */}
        {showContent && (
          <div className='space-y-1.5'>
            <Label className='text-xs font-semibold'>{t('Content')}</Label>
            <div className='bg-muted/30 relative min-w-0 overflow-hidden rounded-md border p-2.5'>
              <Button
                variant='ghost'
                size='sm'
                className='absolute top-1.5 right-1.5 h-5 w-5 p-0'
                onClick={() => copyToClipboard(details)}
                title={t('Copy to clipboard')}
                aria-label={t('Copy to clipboard')}
              >
                {copiedText === details ? (
                  <Check className='size-3 text-green-600' />
                ) : (
                  <Copy className='size-3' />
                )}
              </Button>
              <p className='min-w-0 pr-6 text-xs leading-relaxed break-all whitespace-pre-wrap sm:wrap-break-word'>
                {details}
              </p>
            </div>
          </div>
        )}
      </div>
    </Dialog>
  )
}
