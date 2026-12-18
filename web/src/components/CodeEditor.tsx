import { completeAnyWord, completeFromList } from '@codemirror/autocomplete'
import { indentWithTab } from '@codemirror/commands'
import { javascript, javascriptLanguage, scopeCompletionSource, typescriptLanguage } from '@codemirror/lang-javascript'
import { MSSQL, sql } from '@codemirror/lang-sql'
import { indentUnit, LanguageSupport, StreamLanguage } from '@codemirror/language'
import { csharp } from '@codemirror/legacy-modes/mode/clike'
import { python } from '@codemirror/legacy-modes/mode/python'
import { css } from '@codemirror/legacy-modes/mode/css'
import { json } from '@codemirror/legacy-modes/mode/javascript'
import { html, xml } from '@codemirror/legacy-modes/mode/xml'
import { EditorState, type Extension, Text } from '@codemirror/state'
import { oneDark } from '@codemirror/theme-one-dark'
import { EditorView, keymap } from '@codemirror/view'
import { basicSetup } from 'codemirror'
import { useEffect, useRef } from 'react'
import { vscodeDark } from './vscodeTheme'

// The C# mode only colours code; these give it completions: keywords and the .NET names interviews use.
const CS_WORDS = ('abstract as async await base bool break byte case catch char checked class const continue decimal default delegate do double else enum event explicit extern false finally fixed float for foreach get goto if implicit in init int interface internal is lock long namespace new null object operator out override params private protected public readonly record ref required return sbyte sealed set short sizeof static string struct switch this throw true try typeof uint ulong unchecked unsafe ushort using var virtual void volatile when where while yield ' +
  'Console WriteLine ReadLine String Math Max Min Abs Array Length Count List Dictionary HashSet Queue Stack LinkedList KeyValuePair TryGetValue ContainsKey Add Remove Contains IndexOf Sort Reverse ToArray ToList ToDictionary ' +
  'IEnumerable IQueryable IList ICollection IDictionary Task ValueTask CancellationToken Func Action Exception ArgumentNullException InvalidOperationException StringBuilder Append Span ReadOnlySpan ' +
  'Select Where OrderBy OrderByDescending ThenBy GroupBy Any All First FirstOrDefault Single SingleOrDefault Sum Average Aggregate Distinct Skip Take Join Include ThenInclude AsNoTracking SaveChangesAsync ToListAsync FirstOrDefaultAsync ' +
  'DbContext DbSet ILogger IServiceCollection AddScoped AddSingleton AddTransient ControllerBase ApiController HttpGet HttpPost IActionResult ActionResult Ok NotFound BadRequest Results').split(' ')

// Python: colours plus completions for the keywords and builtins a lesson uses.
const PY_WORDS = ('False None True and as assert async await break class continue def del elif else except finally for from global if import in is lambda match case nonlocal not or pass raise return try while with yield self ' +
  'print len range enumerate zip map filter sorted reversed sum min max abs round any all isinstance issubclass type str int float bool list dict set tuple frozenset bytes open input iter next super property staticmethod classmethod ' +
  'append extend insert pop remove index count sort keys values items get update setdefault add discard join split strip lower upper replace startswith endswith format ' +
  '__init__ __name__ __main__ __repr__ __str__ __eq__ __len__ __iter__ __enter__ __exit__ ValueError TypeError KeyError IndexError Exception RuntimeError').split(' ')
const pyLang = StreamLanguage.define(python)
const csLang = StreamLanguage.define(csharp)
const LANGS: Record<string, () => Extension> = {
  csharp: () => new LanguageSupport(csLang, [csLang.data.of({ autocomplete: completeFromList(CS_WORDS) })]),
  python: () => new LanguageSupport(pyLang, [pyLang.data.of({ autocomplete: completeFromList(PY_WORDS) })]),
  sql: () => sql({ dialect: MSSQL }),
  typescript: () => javascript({ typescript: true }),
  javascript: () => javascript(),
  xml: () => StreamLanguage.define(xml), // .csproj, .props, .config
  html: () => StreamLanguage.define(html), // .html, .cshtml, .razor
  json: () => StreamLanguage.define(json),
  css: () => StreamLanguage.define(css),
  text: () => [], // Markdown, .txt: no colouring
}

export type CodeError = { line: number; col: number; code: string; msg: string }

/** Syntax errors in JavaScript or TypeScript, from the editor's own parser: it catches broken structure, not types. */
export function syntaxErrors(lang: string, code: string): CodeError[] {
  const doc = Text.of(code.split('\n'))
  const out: CodeError[] = []
  ;(lang === 'typescript' ? typescriptLanguage : javascriptLanguage).parser.parse(code).iterate({
    enter: (n) => {
      if (!n.type.isError) return
      const line = doc.lineAt(n.from)
      if (out.some((e) => e.line === line.number)) return // one per line: the parser often reports a run of them
      const near = code.slice(n.from, n.to > n.from ? n.to : n.from + 20).split('\n')[0].trim()
      out.push({ line: line.number, col: n.from - line.from + 1, code: 'syntax', msg: near ? `Unexpected “${near}”` : 'Something is missing here (a bracket, brace or quote?)' })
    },
  })
  return out.slice(0, 10)
}

/** A code box with highlighting, auto-indent, bracket closing and completions. Tab indents; Esc then Tab leaves it. */
type Props = {
  lang?: string; value: string; onChange: (v: string) => void; label: string
  vscode?: boolean // the Code page: VS Code's look, filling its box
  onView?: (v: EditorView | null) => void // for the phone's keys bar
  onCursor?: (line: number, col: number) => void
}

export default function CodeEditor({ lang, value, onChange, label, vscode, onView, onCursor }: Props) {
  const box = useRef<HTMLDivElement>(null)
  const change = useRef(onChange)
  change.current = onChange
  const cursor = useRef(onCursor)
  cursor.current = onCursor
  useEffect(() => {
    const l = LANGS[lang ?? ''] ?? LANGS.csharp
    const js = lang === 'typescript' || lang === 'javascript'
    const view = new EditorView({
      doc: value,
      parent: box.current!,
      extensions: [
        basicSetup, keymap.of([indentWithTab]), indentUnit.of('    '), l(), vscode ? vscodeDark : oneDark,
        EditorState.languageData.of(() => [{ autocomplete: completeAnyWord }]), // names already typed
        ...(js ? [EditorState.languageData.of(() => [{ autocomplete: scopeCompletionSource(globalThis) }])] : []),
        EditorView.contentAttributes.of({ 'aria-label': label, autocapitalize: 'off', autocorrect: 'off', spellcheck: 'false' }),
        ...(vscode ? [] : [EditorView.theme({ '&': { fontSize: '13px', backgroundColor: 'rgb(0 0 0 / 0.35)' }, '.cm-gutters': { backgroundColor: 'transparent' }, '.cm-content': { minHeight: '9rem' }, '.cm-scroller': { maxHeight: '24rem' } })]),
        EditorView.updateListener.of((u) => {
          if (u.docChanged) change.current(u.state.doc.toString())
          if (u.selectionSet || u.docChanged) {
            const head = u.state.selection.main.head, line = u.state.doc.lineAt(head)
            cursor.current?.(line.number, head - line.from + 1)
          }
        }),
      ],
    })
    onView?.(view)
    return () => { onView?.(null); view.destroy() }
  }, [lang, label]) // eslint-disable-line react-hooks/exhaustive-deps -- value only seeds the editor
  return <div ref={box} className={vscode ? 'h-full overflow-hidden' : 'overflow-hidden rounded-2xl border border-white/10 focus-within:border-violet-400/60'} />
}
