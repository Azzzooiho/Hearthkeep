// SPDX-License-Identifier: AGPL-3.0-or-later
import { json } from '@codemirror/lang-json'
import { yaml } from '@codemirror/lang-yaml'
import { HighlightStyle, StreamLanguage, syntaxHighlighting } from '@codemirror/language'
import { properties } from '@codemirror/legacy-modes/mode/properties'
import { toml } from '@codemirror/legacy-modes/mode/toml'
import { shell } from '@codemirror/legacy-modes/mode/shell'
import { EditorState, type Extension } from '@codemirror/state'
import { EditorView, keymap } from '@codemirror/view'
import { tags } from '@lezer/highlight'
import { basicSetup } from 'codemirror'
import { useEffect, useLayoutEffect, useRef } from 'react'

function language(path: string): Extension {
  const ext = path.split('.').pop()?.toLowerCase() ?? ''
  switch (ext) {
    case 'json':
    case 'json5':
    case 'mcmeta':
      return json()
    case 'yml':
    case 'yaml':
      return yaml()
    case 'properties':
    case 'ini':
    case 'cfg':
    case 'conf':
    case 'lang':
      return StreamLanguage.define(properties)
    case 'toml':
      return StreamLanguage.define(toml)
    case 'sh':
      return StreamLanguage.define(shell)
    default:
      return []
  }
}

const theme = EditorView.theme({
  '&': { height: '100%', fontSize: '13px', backgroundColor: 'var(--hk-surface)', color: 'var(--hk-fg)' },
  '.cm-scroller': { fontFamily: 'var(--font-mono)', lineHeight: '1.5' },
  '.cm-gutters': { backgroundColor: 'var(--hk-surface-2)', color: 'var(--hk-muted)', border: 'none' },
  '.cm-activeLine': { backgroundColor: 'color-mix(in srgb, var(--hk-accent) 8%, transparent)' },
  '.cm-activeLineGutter': { backgroundColor: 'color-mix(in srgb, var(--hk-accent) 14%, transparent)' },
  '&.cm-focused': { outline: 'none' },
  '.cm-cursor': { borderLeftColor: 'var(--hk-fg)' },
  '&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection': {
    backgroundColor: 'color-mix(in srgb, var(--hk-accent) 30%, transparent) !important',
  },
})

/** Syntax colours from the page's tokens: the built-in ones suit light only. */
const highlight = HighlightStyle.define([
  { tag: [tags.propertyName, tags.definition(tags.propertyName), tags.attributeName], color: 'var(--hk-syntax-key)' },
  { tag: [tags.keyword, tags.heading, tags.tagName, tags.typeName], color: 'var(--hk-syntax-key)' },
  { tag: [tags.string, tags.special(tags.string), tags.quote], color: 'var(--hk-syntax-string)' },
  { tag: [tags.number, tags.bool, tags.null, tags.atom, tags.literal], color: 'var(--hk-syntax-value)' },
  { tag: [tags.comment, tags.meta], color: 'var(--hk-muted)', fontStyle: 'italic' },
  { tag: tags.invalid, color: 'var(--hk-danger)' },
])

/**
 * CodeMirror 6 editor. Edits are reported with onChange; when `value`
 * changes to something else than the editor holds (a reload), the
 * document is replaced.
 */
export default function CodeEditor({
  path,
  value,
  onChange,
  onSave,
  readOnly,
}: {
  path: string
  value: string
  onChange: (v: string) => void
  onSave?: () => void
  readOnly?: boolean
}) {
  const box = useRef<HTMLDivElement>(null)
  const view = useRef<EditorView | null>(null)
  const cb = useRef({ onChange, onSave })
  useLayoutEffect(() => {
    cb.current = { onChange, onSave }
  })

  useEffect(() => {
    if (!box.current) return
    const v = new EditorView({
      parent: box.current,
      state: EditorState.create({
        doc: value,
        extensions: [
          basicSetup,
          theme,
          syntaxHighlighting(highlight),
          language(path),
          EditorView.lineWrapping,
          EditorState.readOnly.of(!!readOnly),
          keymap.of([
            {
              key: 'Mod-s',
              preventDefault: true,
              run: () => {
                cb.current.onSave?.()
                return true
              },
            },
          ]),
          EditorView.updateListener.of((u) => {
            if (u.docChanged) cb.current.onChange(u.state.doc.toString())
          }),
          EditorView.contentAttributes.of({ 'aria-label': `Contents of ${path}` }),
        ],
      }),
    })
    view.current = v
    return () => {
      v.destroy()
      view.current = null
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- later values are applied below
  }, [path, readOnly])

  useEffect(() => {
    const v = view.current
    if (v && v.state.doc.toString() !== value) {
      v.dispatch({ changes: { from: 0, to: v.state.doc.length, insert: value } })
    }
  }, [value])

  return <div ref={box} className="h-full min-h-0 overflow-hidden" />
}
