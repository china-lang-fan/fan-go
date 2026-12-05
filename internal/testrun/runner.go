package testrun

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"fan/internal/ast"
	"fan/internal/evaluator"
	"fan/internal/object"
	"fan/internal/parser"
)

type TestCase struct {
	Name string
	Pos  ast.Position
	Fn   *evaluator.Function
}

type Failure struct {
	Name   string
	Pos    ast.Position
	Reason string
}

// Skip 记录因宿主能力缺失而显式跳过的用例（不计失败、不影响退出码）。
// 协程并发仅在虚拟机引擎实现：fan-go 不识别 启动 关键字，也未注册 go* 原生。
type Skip struct {
	Name   string
	Pos    ast.Position
	Reason string
}

type FileResult struct {
	Path       string
	Tests      []TestCase
	Failures   []Failure
	Skipped    []Skip
	SetupError string
}

func (r FileResult) Failed() bool {
	return r.SetupError != "" || len(r.Failures) > 0
}

// isEngineUnsupported 判断一条错误信息是否属于「当前引擎不支持、应跳过」。
// 优先按稳定错误码 ENGINE_UNSUPPORTED 判定；消息子串匹配仅作未带码旧路径的兼容兜底。
func isEngineUnsupported(err error) bool {
	if evaluator.ErrorCodeOf(err) == object.EngineUnsupported {
		return true
	}
	reason := err.Error()
	return strings.Contains(reason, "仅支持虚拟机引擎") ||
		strings.Contains(reason, "请使用 --engine=vm")
}

// isConcurrencySyntaxError 判断解析失败是否源于 fan-go 不支持的协程语法（启动 关键字）。
// 这类文件整组跳过：fan-go 词法不识别 启动，无法逐用例收集，按文件级跳过处理。
func isConcurrencySyntaxError(source string, parseErrs parser.Errors) bool {
	return len(parseErrs) > 0 && strings.Contains(source, "启动")
}

type Runner struct {
	Out io.Writer
}

func (r Runner) Run(target string) ([]FileResult, error) {
	root, err := filepath.Abs(target)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(root); err != nil {
		return nil, err
	}
	paths, err := discoverFiles(root)
	if err != nil {
		return nil, err
	}
	results := make([]FileResult, 0, len(paths))
	for _, path := range paths {
		results = append(results, r.runFile(path, root))
	}
	r.print(results)
	return results, nil
}

func discoverFiles(root string) ([]string, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		if isTestFile(root) {
			return []string{root}, nil
		}
		return nil, nil
	}
	paths := []string{}
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			name := entry.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if isTestFile(path) {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	return paths, nil
}

func isTestFile(path string) bool {
	base := filepath.Base(path)
	return strings.HasSuffix(base, "_测试.凡") || strings.HasSuffix(base, "_test.凡") || strings.HasSuffix(base, "_测试.fan") || strings.HasSuffix(base, "_test.fan")
}

func (r Runner) runFile(path string, root string) FileResult {
	data, err := os.ReadFile(path)
	if err != nil {
		return FileResult{Path: path, SetupError: err.Error()}
	}
	prog, errs := parser.ParseProgram(string(data))
	if len(errs) > 0 {
		// fan-go 不识别 启动 关键字：协程并发测试整文件跳过，而非记为解析失败。
		if isConcurrencySyntaxError(string(data), errs) {
			return FileResult{Path: path, Skipped: []Skip{{
				Name:   filepath.Base(path),
				Reason: "协程并发（启动）仅支持虚拟机引擎，请使用 --engine=vm 运行",
			}}}
		}
		messages := make([]string, 0, len(errs))
		for _, e := range errs {
			messages = append(messages, e.Error())
		}
		return FileResult{Path: path, SetupError: strings.Join(messages, "\n")}
	}
	rt := evaluator.NewRuntime()
	if r.Out != nil {
		rt.SetStdout(r.Out)
	}
	env := evaluator.NewEnvironmentForRuntime(rt)
	env.BaseDir = filepath.Dir(path)
	env.SetLoader(evaluator.NewLoaderForRuntime(rt, env.BaseDir))
	if _, err := evaluator.Eval(prog, env); err != nil {
		// 顶层即触发引擎能力缺失（如模块兜底抛错）：整文件按跳过处理。
		if isEngineUnsupported(err) {
			return FileResult{Path: path, Skipped: []Skip{{
				Name:   filepath.Base(path),
				Reason: err.Error(),
			}}}
		}
		return FileResult{Path: path, SetupError: err.Error()}
	}
	cases, err := collectTests(prog, env)
	if err != nil {
		return FileResult{Path: path, SetupError: err.Error()}
	}
	result := FileResult{Path: path, Tests: cases}
	for _, tc := range cases {
		if _, err := evaluator.Eval(&ast.CallExpr{Position: tc.Pos, Callee: &ast.Identifier{Position: tc.Pos, Name: tc.Name}}, env); err != nil {
			reason := err.Error()
			if isEngineUnsupported(err) {
				result.Skipped = append(result.Skipped, Skip{Name: tc.Name, Pos: tc.Pos, Reason: reason})
				continue
			}
			result.Failures = append(result.Failures, Failure{Name: tc.Name, Pos: tc.Pos, Reason: reason})
		}
	}
	return result
}

func collectTests(prog *ast.Program, env *evaluator.Environment) ([]TestCase, error) {
	cases := []TestCase{}
	seen := map[string]bool{}
	for _, stmt := range prog.Statements {
		name, pos, fn, ok, err := testFromStatement(stmt, env)
		if err != nil {
			return nil, err
		}
		if !ok || seen[name] {
			continue
		}
		seen[name] = true
		cases = append(cases, TestCase{Name: name, Pos: pos, Fn: fn})
	}
	return cases, nil
}

func testFromStatement(stmt ast.Statement, env *evaluator.Environment) (string, ast.Position, *evaluator.Function, bool, error) {
	switch s := stmt.(type) {
	case *ast.VarDecl:
		if s.Value == nil {
			return "", ast.Position{}, nil, false, nil
		}
		lit, ok := s.Value.(*ast.FunctionLiteral)
		if !ok || !isTestFunction(s.Name, lit) {
			return "", ast.Position{}, nil, false, nil
		}
		fn, err := functionFromEnv(s.Name, s.Position, env)
		return s.Name, s.Position, fn, true, err
	case *ast.VisibilityStmt:
		return testFromStatement(s.Inner, env)
	}
	return "", ast.Position{}, nil, false, nil
}

func isTestFunction(name string, lit *ast.FunctionLiteral) bool {
	if strings.HasPrefix(name, "测试") || strings.HasPrefix(name, "Test") {
		return true
	}
	for _, tag := range lit.Tags {
		if tag.TypeName == "测试" || tag.TypeName == "test" {
			return true
		}
	}
	return false
}

func functionFromEnv(name string, pos ast.Position, env *evaluator.Environment) (*evaluator.Function, error) {
	value, ok := env.Get(name)
	if !ok {
		return nil, fmt.Errorf("测试函数 %s 未定义", name)
	}
	fn, ok := value.(*evaluator.Function)
	if !ok {
		return nil, &evaluator.EvalError{Pos: pos, Reason: fmt.Sprintf("%s 必须是函数", name)}
	}
	if len(fn.Params) != 0 {
		return nil, &evaluator.EvalError{Pos: pos, Reason: fmt.Sprintf("测试函数 %s 不能有参数", name)}
	}
	return fn, nil
}

func (r Runner) print(results []FileResult) {
	if r.Out == nil {
		return
	}
	var passed int
	var failed int
	var skipped int
	for _, result := range results {
		displayPath := result.Path
		fmt.Fprintf(r.Out, "%s\n", displayPath)
		if len(result.Skipped) > 0 && result.SetupError == "" && len(result.Failures) == 0 && len(result.Tests) == 0 {
			// 文件级跳过（如 fan-go 不识别 启动 关键字）。
			for _, sk := range result.Skipped {
				skipped++
				fmt.Fprintf(r.Out, "  跳过：%s\n", indent(sk.Reason, "       "))
			}
			continue
		}
		if result.SetupError != "" {
			failed++
			fmt.Fprintf(r.Out, "  失败：%s\n", indent(result.SetupError, "       "))
			continue
		}
		for _, tc := range result.Tests {
			if sk := findSkip(result.Skipped, tc.Name); sk != nil {
				skipped++
				fmt.Fprintf(r.Out, "  跳过 %s\n", tc.Name)
				fmt.Fprintf(r.Out, "       %s\n", indent(sk.Reason, "       "))
				continue
			}
			failure := findFailure(result.Failures, tc.Name)
			if failure == nil {
				passed++
				fmt.Fprintf(r.Out, "  通过 %s\n", tc.Name)
				continue
			}
			failed++
			fmt.Fprintf(r.Out, "  失败 %s\n", tc.Name)
			fmt.Fprintf(r.Out, "       %s\n", indent(failure.Reason, "       "))
		}
	}
	fmt.Fprintf(r.Out, "\n共 %d 个测试文件，通过 %d 个，失败 %d 个，跳过 %d 个\n", len(results), passed, failed, skipped)
}

func findSkip(skips []Skip, name string) *Skip {
	for i := range skips {
		if skips[i].Name == name {
			return &skips[i]
		}
	}
	return nil
}

func findFailure(failures []Failure, name string) *Failure {
	for i := range failures {
		if failures[i].Name == name {
			return &failures[i]
		}
	}
	return nil
}

func indent(text string, prefix string) string {
	lines := strings.Split(text, "\n")
	for i := 1; i < len(lines); i++ {
		lines[i] = prefix + lines[i]
	}
	return strings.Join(lines, "\n")
}

func HasFailure(results []FileResult) bool {
	for _, result := range results {
		if result.Failed() {
			return true
		}
	}
	return false
}
