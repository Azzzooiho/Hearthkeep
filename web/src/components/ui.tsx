// SPDX-License-Identifier: AGPL-3.0-or-later
import clsx from 'clsx'
import { AlertTriangle, CircleAlert, Info, Loader2 } from 'lucide-react'
import { forwardRef, useId, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode } from 'react'
import { t } from '../lib/i18n'

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger'

const variants: Record<Variant, string> = {
  primary: 'bg-accent text-accent-fg hover:brightness-110 disabled:opacity-60',
  secondary: 'bg-surface-2 text-fg border border-border hover:bg-border/60 disabled:opacity-60',
  ghost: 'text-fg hover:bg-surface-2 disabled:opacity-60',
  danger: 'bg-danger text-danger-fg hover:brightness-110 disabled:opacity-60',
}

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant
  loading?: boolean
  icon?: ReactNode
}

/** Touch-friendly button: at least 44px tall, as recommended for mobile. */
export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { variant = 'primary', loading, icon, className, children, disabled, type = 'button', ...rest },
  ref,
) {
  return (
    <button
      ref={ref}
      type={type}
      disabled={disabled || loading}
      className={clsx(
        'inline-flex min-h-11 items-center justify-center gap-2 rounded-lg px-4 text-sm font-medium transition active:translate-y-px',
        'disabled:cursor-not-allowed',
        variants[variant],
        className,
      )}
      {...rest}
    >
      {loading ? <Loader2 className="size-4 animate-spin" aria-hidden /> : icon}
      {children}
    </button>
  )
})

export interface FieldProps extends InputHTMLAttributes<HTMLInputElement> {
  label: string
  hint?: ReactNode
  error?: string
}

export const Field = forwardRef<HTMLInputElement, FieldProps>(function Field(
  { label, hint, error, className, id, ...rest },
  ref,
) {
  const auto = useId()
  const inputId = id ?? auto
  const hintId = `${inputId}-hint`
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={inputId} className="text-sm font-medium">
        {label}
      </label>
      <input
        ref={ref}
        id={inputId}
        aria-invalid={error ? true : undefined}
        aria-describedby={hint || error ? hintId : undefined}
        className={clsx(
          'min-h-11 rounded-lg border bg-surface px-3 text-base text-fg placeholder:text-muted/70',
          'focus:border-accent focus:outline-none',
          error ? 'border-danger' : 'border-border',
          className,
        )}
        {...rest}
      />
      {(error || hint) && (
        <p id={hintId} className={clsx('text-sm', error ? 'text-danger' : 'text-muted')}>
          {error || hint}
        </p>
      )}
    </div>
  )
})

export function Card({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <section className={clsx('rounded-xl border border-border bg-surface p-4 sm:p-5', className)}>{children}</section>
  )
}

export function CardTitle({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <div className="mb-3 flex items-center justify-between gap-3">
      <h2 className="text-lg leading-snug">{children}</h2>
      {action}
    </div>
  )
}

type Tone = 'info' | 'warning' | 'critical'

const tones: Record<Tone, { cls: string; Icon: typeof Info }> = {
  info: { cls: 'border-info/40 bg-info/10 text-fg', Icon: Info },
  warning: { cls: 'border-warn/50 bg-warn/10 text-fg', Icon: AlertTriangle },
  critical: { cls: 'border-danger/50 bg-danger/10 text-fg', Icon: CircleAlert },
}

export function Alert({ tone = 'info', title, children }: { tone?: Tone; title?: string; children: ReactNode }) {
  const { cls, Icon } = tones[tone]
  const iconColor = tone === 'info' ? 'text-info' : tone === 'warning' ? 'text-warn' : 'text-danger'
  return (
    <div role={tone === 'info' ? 'status' : 'alert'} className={clsx('flex gap-3 rounded-lg border p-3 text-sm', cls)}>
      <Icon className={clsx('mt-0.5 size-4 shrink-0', iconColor)} aria-hidden />
      <div className="min-w-0">
        {title && <p className="font-medium">{title}</p>}
        <div className="text-fg/90">{children}</div>
      </div>
    </div>
  )
}

export function Spinner({ label = t('ui:loading') }: { label?: string }) {
  return (
    <div className="flex items-center justify-center gap-2 p-6 text-muted" role="status">
      <Loader2 className="size-5 animate-spin" aria-hidden />
      <span className="text-sm">{label}…</span>
    </div>
  )
}

/** A labelled horizontal usage bar. */
export function Meter({ label, value, detail }: { label: string; value: number; detail: string }) {
  const pct = Math.round(value)
  const color = pct >= 90 ? 'bg-danger' : pct >= 75 ? 'bg-warn' : 'bg-accent'
  return (
    <div>
      <div className="mb-1 flex justify-between text-sm">
        <span className="text-muted">{label}</span>
        <span className="tabular-nums">{detail}</span>
      </div>
      <div
        className="h-2 overflow-hidden rounded-full bg-surface-2"
        role="meter"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={pct}
      >
        <div className={clsx('h-full rounded-full transition-all', color)} style={{ width: `${pct}%` }} />
      </div>
    </div>
  )
}

export function Logo({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 64 64" className={className} aria-hidden>
      <rect width="64" height="64" rx="14" fill="#28160f" />
      <path
        d="M14 50h36M20 50V30l12-10 12 10v20"
        fill="none"
        stroke="#e8a15c"
        strokeWidth="4"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <path d="M32 46c-4 0-6-3-6-6 0-4 4-6 4-10 3 2 8 6 8 10 0 3-2 6-6 6z" fill="#f97316" />
    </svg>
  )
}
