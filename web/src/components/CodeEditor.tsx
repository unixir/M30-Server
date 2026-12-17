import { completeAnyWord, completeFromList } from '@codemirror/autocomplete'
import { indentWithTab } from '@codemirror/commands'
import { javascript, scopeCompletionSource } from '@codemirror/lang-javascript'
import { MSSQL, sql } from '@codemirror/lang-sql'
import { indentUnit, LanguageSupport, StreamLanguage } from '@codemirror/language'
import { csharp } from '@codemirror/legacy-modes/mode/clike'
import { EditorState } from '@codemirror/state'
import { oneDark } from '@codemirror/theme-one-dark'
import { EditorView, keymap } from '@codemirror/view'
import { basicSetup } from 'codemirror'
import { useEffect, useRef } from 'react'

// The C# mode only colours code; these give it completions: keywords and the .NET names interviews use.
const CS_WORDS = ('abstract as async await base bool break byte case catch char checked class const continue decimal default delegate do double else enum event explicit extern false finally fixed float for foreach get goto if implicit in init int interface internal is lock long namespace new null object operator out override params private protected public readonly record ref required return sbyte sealed set short sizeof static string struct switch this throw true try typeof uint ulong unchecked unsafe ushort using var virtual void volatile when where while yield ' +
  'Console WriteLine ReadLine String Math Max Min Abs Array Length Count List Dictionary HashSet Queue Stack LinkedList KeyValuePair TryGetValue ContainsKey Add Remove Contains IndexOf Sort Reverse ToArray ToList ToDictionary ' +
  'IEnumerable IQueryable IList ICollection IDictionary Task ValueTask CancellationToken Func Action Exception ArgumentNullException InvalidOperationException StringBuilder Append Span ReadOnlySpan ' +
  'Select Where OrderBy OrderByDescending ThenBy GroupBy Any All First FirstOrDefault Single SingleOrDefault Sum Average Aggregate Distinct Skip Take Join Include ThenInclude AsNoTracking SaveChangesAsync ToListAsync FirstOrDefaultAsync ' +
  'DbContext DbSet ILogger IServiceCollection AddScoped AddSingleton AddTransient ControllerBase ApiController HttpGet HttpPost IActionResult ActionResult Ok NotFound BadRequest Results').split(' ')

const csLang = StreamLanguage.define(csharp)
const LANGS: Record<string, () => LanguageSupport> = {
  csharp: () => new LanguageSupport(csLang, [csLang.data.of({ autocomplete: completeFromList(CS_WORDS) })]),
  sql: () => sql({ dialect: MSSQL }),
  typescript: () => javascript({ typescript: true }),
  javascript: () => javascript(),
}

/** A code box with highlighting, auto-indent, bracket closing and completions. Tab indents; Esc then Tab leaves it. */
export default function CodeEditor({ lang, value, onChange, label }: { lang?: string; value: string; onChange: (v: string) => void; label: string }) {
  const box = useRef<HTMLDivElement>(null)
  const change = useRef(onChange)
  change.current = onChange
  useEffect(() => {
    const l = LANGS[lang ?? ''] ?? LANGS.csharp
    const js = lang === 'typescript' || lang === 'javascript'
    const view = new EditorView({
      doc: value,
      parent: box.current!,
      extensions: [
        basicSetup, keymap.of([indentWithTab]), indentUnit.of('    '), l(), oneDark,
        EditorState.languageData.of(() => [{ autocomplete: completeAnyWord }]), // names already typed
        ...(js ? [EditorState.languageData.of(() => [{ autocomplete: scopeCompletionSource(globalThis) }])] : []),
        EditorView.contentAttributes.of({ 'aria-label': label, autocapitalize: 'off', autocorrect: 'off', spellcheck: 'false' }),
        EditorView.theme({ '&': { fontSize: '13px', backgroundColor: 'rgb(0 0 0 / 0.35)' }, '.cm-gutters': { backgroundColor: 'transparent' }, '.cm-content': { minHeight: '9rem' }, '.cm-scroller': { maxHeight: '24rem' } }),
        EditorView.updateListener.of((u) => { if (u.docChanged) change.current(u.state.doc.toString()) }),
      ],
    })
    return () => view.destroy()
  }, [lang, label]) // eslint-disable-line react-hooks/exhaustive-deps -- value only seeds the editor
  return <div ref={box} className="overflow-hidden rounded-2xl border border-white/10 focus-within:border-violet-400/60" />
}
