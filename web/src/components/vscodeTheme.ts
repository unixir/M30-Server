import { HighlightStyle, syntaxHighlighting } from '@codemirror/language'
import { EditorView } from '@codemirror/view'
import { tags as t } from '@lezer/highlight'

// VS Code's Dark+ colours, for the Code page.
const mono = "Consolas, 'Cascadia Code', 'Cascadia Mono', Menlo, 'Roboto Mono', 'Droid Sans Mono', 'Courier New', monospace"

export const vscodeDark = [
  EditorView.theme({
    '&': { color: '#d4d4d4', backgroundColor: '#1e1e1e', height: '100%', fontSize: '14px' },
    '.cm-scroller': { fontFamily: mono, lineHeight: '1.55' },
    '.cm-content': { caretColor: '#aeafad', paddingBottom: '40vh' }, // like VS Code: scroll past the last line
    '.cm-cursor, .cm-dropCursor': { borderLeftColor: '#aeafad', borderLeftWidth: '2px' },
    '&.cm-focused .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection': { backgroundColor: '#264f78' },
    '.cm-activeLine': { backgroundColor: 'transparent', outline: '1px solid #282828' },
    '.cm-gutters': { backgroundColor: '#1e1e1e', color: '#6e7681', border: 'none' },
    '.cm-lineNumbers .cm-gutterElement': { padding: '0 12px 0 16px' },
    '.cm-activeLineGutter': { backgroundColor: 'transparent', color: '#cccccc' },
    '.cm-foldGutter .cm-gutterElement': { color: '#c5c5c5' },
    '&.cm-focused .cm-matchingBracket': { backgroundColor: 'transparent', outline: '1px solid #888888' },
    '.cm-selectionMatch': { backgroundColor: '#3a3d41' },
    '.cm-searchMatch': { backgroundColor: '#623315', outline: '1px solid #ea5c00' },
    '.cm-searchMatch.cm-searchMatch-selected': { backgroundColor: '#515c6a' },
    '.cm-panels': { backgroundColor: '#252526', color: '#cccccc' },
    '.cm-panels input, .cm-panels button': { fontSize: '13px' },
    '.cm-tooltip': { backgroundColor: '#252526', border: '1px solid #454545', color: '#cccccc' },
    '.cm-tooltip-autocomplete > ul': { fontFamily: mono },
    '.cm-tooltip-autocomplete > ul > li[aria-selected]': { backgroundColor: '#04395e', color: '#ffffff' },
    '.cm-foldPlaceholder': { backgroundColor: '#3a3d41', border: 'none', color: '#cccccc' },
  }, { dark: true }),
  syntaxHighlighting(HighlightStyle.define([
    { tag: [t.keyword, t.modifier, t.operatorKeyword, t.bool, t.null, t.self, t.atom], color: '#569cd6' },
    { tag: [t.controlKeyword, t.moduleKeyword], color: '#c586c0' },
    { tag: [t.string, t.special(t.string), t.regexp, t.attributeValue], color: '#ce9178' },
    { tag: [t.number, t.unit], color: '#b5cea8' },
    { tag: [t.comment, t.lineComment, t.blockComment, t.docComment], color: '#6a9955' },
    { tag: [t.typeName, t.className, t.namespace, t.standard(t.typeName)], color: '#4ec9b0' },
    { tag: [t.function(t.variableName), t.function(t.propertyName), t.macroName], color: '#dcdcaa' },
    { tag: [t.variableName, t.propertyName, t.attributeName, t.definition(t.variableName)], color: '#9cdcfe' },
    { tag: [t.tagName, t.angleBracket], color: '#569cd6' },
    { tag: [t.meta, t.processingInstruction, t.documentMeta], color: '#9b9b9b' },
    { tag: [t.heading, t.strong], color: '#569cd6', fontWeight: 'bold' },
    { tag: t.invalid, color: '#f44747' },
  ])),
]
