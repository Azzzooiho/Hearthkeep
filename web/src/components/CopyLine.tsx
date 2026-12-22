// SPDX-License-Identifier: AGPL-3.0-or-later
import { Check, Copy } from 'lucide-react'
import { useState } from 'react'
import { copyText } from '../lib/clipboard'
import { Button } from './ui'
import { t } from '../lib/i18n'

/** Text with a copy button: addresses, invitation links. */
export function CopyLine({ text, label = t('copyLine:copyAddress') }: { text: string; label?: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <div className="flex items-center gap-2 rounded-lg border border-border bg-surface-2 p-1 pl-3">
      <code className="min-w-0 flex-1 font-mono break-all">{text}</code>
      <Button
        variant="ghost"
        className="px-3"
        aria-label={label}
        onClick={() =>
          void copyText(text).then((ok) => {
            if (!ok) return
            setCopied(true)
            setTimeout(() => setCopied(false), 1500)
          })
        }
      >
        {copied ? <Check className="size-4 text-ok" /> : <Copy className="size-4" />}
      </Button>
    </div>
  )
}
