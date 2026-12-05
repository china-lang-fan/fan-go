package testrun

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fan/internal/ast"
	"fan/internal/parser"
	"fan/internal/sdkpath"
)

func copySDKFile(t *testing.T, dir, relPath string) {
	t.Helper()
	srcPath, err := sdkpath.ModuleFile(relPath)
	if err != nil {
		t.Fatalf("定位 %s 失败：%v", relPath, err)
	}
	data, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatalf("读取 %s 失败：%v", relPath, err)
	}
	dst := filepath.Join(dir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		t.Fatalf("创建模块目录失败：%v", err)
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		t.Fatalf("写入 %s 失败：%v", relPath, err)
	}
}

func TestRunnerPassingAndFailing(t *testing.T) {
	dir := t.TempDir()
	copySDKFile(t, dir, "基础/系统.凡")
	copySDKFile(t, dir, "基础/测试.凡")
	src := `导入 "基础/测试" 作为 断言模块

函数 测试通过()
    断言模块.断言相等(1, 1)
结束

函数 测试失败()
    断言模块.断言相等(1, 2)
结束
`
	if err := os.WriteFile(filepath.Join(dir, "示例_测试.凡"), []byte(src), 0o600); err != nil {
		t.Fatalf("写入测试文件失败：%v", err)
	}
	var out bytes.Buffer
	results, err := Runner{Out: &out}.Run(dir)
	if err != nil {
		t.Fatalf("运行测试失败：%v", err)
	}
	if len(results) != 1 {
		t.Fatalf("结果数量为 %d，期望 1", len(results))
	}
	if len(results[0].Tests) != 2 {
		t.Fatalf("测试数量为 %d，期望 2", len(results[0].Tests))
	}
	if len(results[0].Failures) != 1 {
		t.Fatalf("失败数量为 %d，期望 1", len(results[0].Failures))
	}
	if results[0].Failures[0].Name != "测试失败" {
		t.Fatalf("失败用例为 %s，期望 测试失败", results[0].Failures[0].Name)
	}
	if !strings.Contains(out.String(), "通过 测试通过") || !strings.Contains(out.String(), "失败 测试失败") {
		t.Fatalf("输出不符合期望：%s", out.String())
	}
}

func TestRunnerTaggedTest(t *testing.T) {
	dir := t.TempDir()
	copySDKFile(t, dir, "基础/系统.凡")
	copySDKFile(t, dir, "基础/测试.凡")
	src := `导入 "基础/测试" 作为 断言模块

@测试
函数 标签用例()
    断言模块.断言为真(真)
结束
`
	if err := os.WriteFile(filepath.Join(dir, "标签_测试.凡"), []byte(src), 0o600); err != nil {
		t.Fatalf("写入测试文件失败：%v", err)
	}
	progAST, parseErrs := parser.ParseProgram(src)
	t.Logf("parse errors: %v", parseErrs)
	for i, stmt := range progAST.Statements {
		t.Logf("stmt %d: %T %s", i, stmt, stmt.String())
		if decl, ok := stmt.(*ast.VarDecl); ok {
			if lit, ok := decl.Value.(*ast.FunctionLiteral); ok {
				t.Logf("stmt %d: %s tags %d", i, decl.Name, len(lit.Tags))
			}
		}
	}
	results, err := Runner{Out: &bytes.Buffer{}}.Run(dir)
	if err != nil {
		t.Fatalf("运行测试失败：%v", err)
	}
	if len(results) != 1 || results[0].SetupError != "" {
		t.Fatalf("setup failed: %+v", results)
	}
	if len(results[0].Tests) != 1 || results[0].Tests[0].Name != "标签用例" {
		t.Fatalf("未识别标签测试：%+v", results[0].Tests)
	}
	if results[0].Failed() {
		t.Fatalf("标签测试不应失败：%+v", results[0].Failures)
	}
}

func TestRunnerSetupError(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "坏_测试.凡"), []byte("函数 测试坏("), 0o600); err != nil {
		t.Fatalf("写入测试文件失败：%v", err)
	}
	results, err := Runner{Out: &bytes.Buffer{}}.Run(dir)
	if err != nil {
		t.Fatalf("运行测试失败：%v", err)
	}
	if !results[0].Failed() || results[0].SetupError == "" {
		t.Fatalf("期望初始化失败，实际 %+v", results[0])
	}
}

// 测试文件自身语法合法，但它导入的库模块含协程关键字 启动（fan-go 不识别）。
// 这类「引擎能力缺失」应整文件跳过，而不是记为失败，与测试文件自身含 启动 的处理一致。
func TestRunnerSkipsWhenImportedModuleUsesCoroutine(t *testing.T) {
	dir := t.TempDir()
	copySDKFile(t, dir, "基础/系统.凡")
	copySDKFile(t, dir, "基础/测试.凡")

	// 被测库模块：含 启动，fan-go 解析期失败，应被标记 ENGINE_UNSUPPORTED。
	modDir := filepath.Join(dir, "库", "并发")
	if err := os.MkdirAll(modDir, 0o700); err != nil {
		t.Fatalf("建模块目录失败：%v", err)
	}
	modSrc := `导入 "并发/并发" 作为 并发
公开 函数 跑()
    变量 管 = 并发.创建管道(1)
    变量 任务 = 启动 函数()
        并发.发送(管, 1)
    结束
    并发.等待(任务)
结束
`
	if err := os.WriteFile(filepath.Join(modDir, "协程.凡"), []byte(modSrc), 0o600); err != nil {
		t.Fatalf("写入库模块失败：%v", err)
	}

	// 测试文件放临时目录根，base 即根，可根相对导入 基础/测试 与 库/并发/协程。
	testSrc := `导入 "基础/测试" 作为 测试模块
导入 "库/并发/协程" 作为 协程模块

函数 测试协程()
    测试模块.断言为真(真)
结束
`
	if err := os.WriteFile(filepath.Join(dir, "协程_测试.凡"), []byte(testSrc), 0o600); err != nil {
		t.Fatalf("写入测试文件失败：%v", err)
	}

	results, err := Runner{Out: &bytes.Buffer{}}.Run(dir)
	if err != nil {
		t.Fatalf("运行测试失败：%v", err)
	}
	if len(results) != 1 {
		t.Fatalf("结果数量为 %d，期望 1", len(results))
	}
	r := results[0]
	if r.Failed() {
		t.Fatalf("协程测试应跳过而非失败：%+v", r)
	}
	if len(r.Skipped) != 1 {
		t.Fatalf("应跳过 1 项，实际 %+v", r.Skipped)
	}
}

// 与协程无关的普通模块解析失败仍应记为 SetupError，不被 ENGINE_UNSUPPORTED 规则误吞。
func TestRunnerImportedModuleParseErrorStillFails(t *testing.T) {
	dir := t.TempDir()
	copySDKFile(t, dir, "基础/系统.凡")
	copySDKFile(t, dir, "基础/测试.凡")

	modDir := filepath.Join(dir, "库", "普通")
	if err := os.MkdirAll(modDir, 0o700); err != nil {
		t.Fatalf("建模块目录失败：%v", err)
	}
	// 语法残缺且不含 启动，应走普通解析失败路径。
	if err := os.WriteFile(filepath.Join(modDir, "坏模块.凡"), []byte("公开 函数 坏("), 0o600); err != nil {
		t.Fatalf("写入库模块失败：%v", err)
	}

	testSrc := `导入 "基础/测试" 作为 测试模块
导入 "库/普通/坏模块" 作为 坏模块

函数 测试普通()
    测试模块.断言为真(真)
结束
`
	if err := os.WriteFile(filepath.Join(dir, "普通_测试.凡"), []byte(testSrc), 0o600); err != nil {
		t.Fatalf("写入测试文件失败：%v", err)
	}

	results, err := Runner{Out: &bytes.Buffer{}}.Run(dir)
	if err != nil {
		t.Fatalf("运行测试失败：%v", err)
	}
	// 两个测试文件中，协程场景不存在；这里只有普通文件，应 SetupError 且不跳过。
	var target *FileResult
	for i := range results {
		if strings.HasSuffix(results[i].Path, "普通_测试.凡") {
			target = &results[i]
		}
	}
	if target == nil {
		t.Fatalf("未找到普通测试文件结果：%+v", results)
	}
	if target.SetupError == "" || len(target.Skipped) != 0 {
		t.Fatalf("普通模块解析失败应记为 SetupError 且不跳过，实际 %+v", target)
	}
}
