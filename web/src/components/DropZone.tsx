// SPDX-License-Identifier: AGPL-3.0-or-later
import clsx from 'clsx'
import { useState, type ReactNode } from 'react'

/** An area that files can be dropped on. */
export function DropZone({
  onFiles,
  disabled,
  className,
  children,
}: {
  onFiles: (files: FileList) => void
  disabled?: boolean
  className?: string
  children: ReactNode
}) {
  const [over, setOver] = useState(false)
  const files = (e: React.DragEvent) => !disabled && Array.from(e.dataTransfer.types).includes('Files')
  return (
    <div
      className={clsx(className, over && 'rounded-xl ring-2 ring-accent')}
      onDragOver={(e) => {
        if (!files(e)) return
        e.preventDefault()
        setOver(true)
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver(false)
      }}
      onDrop={(e) => {
        if (!files(e)) return
        e.preventDefault()
        setOver(false)
        onFiles(e.dataTransfer.files)
      }}
    >
      {children}
    </div>
  )
}
