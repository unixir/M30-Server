using System.Text.Json;
using Microsoft.CodeAnalysis;
using Microsoft.CodeAnalysis.CSharp;
using Microsoft.CodeAnalysis.CSharp.Scripting;
using Microsoft.CodeAnalysis.CSharp.Syntax;
using Microsoft.CodeAnalysis.Scripting;

// Reads C# on stdin. Two modes:
//  (none) check: prints compile errors as JSON: [{"line":3,"col":5,"code":"CS1002","msg":"; expected"}]. An answer is a
//         snippet (a method, a class, a few statements) that uses types it doesn't define, like an Order or a DbContext.
//         So it is compiled both as a script and as a file, the one with fewer errors wins, "name not found" errors are
//         left out, and so is anything inside the arguments of a call the compiler couldn't resolve (it only guesses there).
//  run:   compiles it as a script and runs it; the program's output is this process's output, and the value of a last
//         bare expression is printed. Compile errors: the same JSON on stdout and exit code 113. The server runs this as
//         a low-privilege user with limits (internal/career/run_linux.go).
string[] imports = ["System", "System.Collections.Generic", "System.Diagnostics", "System.IO", "System.Linq", "System.Text",
    "System.Text.RegularExpressions", "System.Threading", "System.Threading.Tasks"];
var usings = string.Concat(imports.Select(i => $"using {i}; ")) + "\n";
string[] skip = ["CS0246", "CS0103", "CS0234", "CS0012", "CS0426", "CS5001"]; // unknown type/name/namespace; no Main

var code = Console.In.ReadToEnd();
var dir = Path.GetDirectoryName(typeof(object).Assembly.Location);
var refs = ((string)AppContext.GetData("TRUSTED_PLATFORM_ASSEMBLIES")!).Split(Path.PathSeparator)
    .Where(p => Path.GetDirectoryName(p) == dir) // the .NET libraries, not this tool's own
    .Select(p => MetadataReference.CreateFromFile(p)).ToList();

string Json(IEnumerable<Diagnostic> ds, int skipLines) => JsonSerializer.Serialize(ds.OrderBy(d => d.Location.SourceSpan.Start).Take(20).Select(d =>
{
    var p = d.Location.GetLineSpan().StartLinePosition;
    return new { line = Math.Max(1, p.Line + 1 - skipLines), col = p.Character + 1, code = d.Id, msg = d.GetMessage() };
}));

if (args is ["run"])
{
    var script = CSharpScript.Create(code, ScriptOptions.Default.WithReferences(refs).WithImports(imports).WithEmitDebugInformation(true));
    var errs = script.Compile().Where(d => d.Severity == DiagnosticSeverity.Error).ToList();
    if (errs.Count > 0)
    {
        Console.WriteLine(Json(errs, 0));
        return 113;
    }
    try
    {
        var state = await script.RunAsync();
        if (state.ReturnValue is not null)
            Console.WriteLine(state.ReturnValue);
        return 0;
    }
    catch (Exception e)
    {
        Console.Out.Flush();
        var mine = (e.StackTrace ?? "").Split('\n').Where(l => l.Contains("Submission#")).Select(l => l.Trim()); // your code only
        Console.Error.WriteLine($"Unhandled {e.GetType().Name}: {e.Message}\n{string.Join("\n", mine)}");
        return 1;
    }
}

List<Diagnostic> Errors(SourceCodeKind kind)
{
    var tree = CSharpSyntaxTree.ParseText(usings + code, new CSharpParseOptions(LanguageVersion.Latest, kind: kind));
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

var asScript = Errors(SourceCodeKind.Script);
var asFile = asScript.Count == 0 ? asScript : Errors(SourceCodeKind.Regular);
Console.WriteLine(Json(asScript.Count <= asFile.Count ? asScript : asFile, 1)); // line 1 is the usings
return 0;
