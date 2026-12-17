using System.Text.Json;
using Microsoft.CodeAnalysis;
using Microsoft.CodeAnalysis.CSharp;
using Microsoft.CodeAnalysis.CSharp.Syntax;

// Reads a C# answer on stdin and prints its compile errors as JSON: [{"line":3,"col":5,"code":"CS1002","msg":"; expected"}].
// An answer is a snippet (a method, a class, a few statements) that uses types it doesn't define, like an Order or a
// DbContext. So it is compiled both as a script and as a file, the one with fewer errors wins, "name not found" errors
// are left out, and so is anything inside the arguments of a call the compiler couldn't resolve (it only guesses there).
const string Usings = "using System; using System.Collections.Generic; using System.Diagnostics; using System.IO; using System.Linq; " +
    "using System.Text; using System.Text.RegularExpressions; using System.Threading; using System.Threading.Tasks;\n";
string[] skip = ["CS0246", "CS0103", "CS0234", "CS0012", "CS0426", "CS5001"]; // unknown type/name/namespace; no Main

var code = Console.In.ReadToEnd();
var dir = Path.GetDirectoryName(typeof(object).Assembly.Location);
var refs = ((string)AppContext.GetData("TRUSTED_PLATFORM_ASSEMBLIES")!).Split(Path.PathSeparator)
    .Where(p => Path.GetDirectoryName(p) == dir) // the .NET libraries, not this tool's own
    .Select(p => MetadataReference.CreateFromFile(p)).ToList();

List<Diagnostic> Errors(SourceCodeKind kind)
{
    var tree = CSharpSyntaxTree.ParseText(Usings + code, new CSharpParseOptions(LanguageVersion.Latest, kind: kind));
    var comp = kind == SourceCodeKind.Script
        ? CSharpCompilation.CreateScriptCompilation("answer", tree, refs)
        : CSharpCompilation.Create("answer", [tree], refs, new CSharpCompilationOptions(OutputKind.ConsoleApplication));
    var parse = comp.GetParseDiagnostics().Where(d => d.Severity == DiagnosticSeverity.Error).ToList();
    if (parse.Count > 0)
        return parse;
    var model = comp.GetSemanticModel(tree);
    var root = tree.GetRoot();
    bool guessed(Diagnostic d) => d.Location.SourceTree == tree && root.FindNode(d.Location.SourceSpan).AncestorsAndSelf()
        .OfType<ArgumentListSyntax>().Any(a => a.Parent is InvocationExpressionSyntax inv && model.GetSymbolInfo(inv) is { Symbol: null, CandidateSymbols.Length: 0 });
    return comp.GetDiagnostics().Where(d => d.Severity == DiagnosticSeverity.Error && !skip.Contains(d.Id) && !guessed(d)).ToList();
}

var script = Errors(SourceCodeKind.Script);
var file = script.Count == 0 ? script : Errors(SourceCodeKind.Regular);
var best = script.Count <= file.Count ? script : file;
Console.WriteLine(JsonSerializer.Serialize(best.OrderBy(d => d.Location.SourceSpan.Start).Take(20).Select(d =>
{
    var p = d.Location.GetLineSpan().StartLinePosition;
    return new { line = Math.Max(1, p.Line), col = p.Character + 1, code = d.Id, msg = d.GetMessage() }; // line 0 is Usings
})));
