package tests

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestOperationBoundaries 约束可提取契约、规则核心和积分写路径，允许证据适配器使用原业务模型。
func TestOperationBoundaries(t *testing.T) {
	fs := token.NewFileSet()
	for _, dir := range []string{"internal/operation", "model", "controller", "service", "service/director"} {
		files, err := filepath.Glob(filepath.Join("..", dir, "*.go"))
		require.NoError(t, err)
		require.NotEmpty(t, files)
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fs, path, nil, 0)
			require.NoError(t, err)
			base := filepath.Base(path)
			core := dir == "model" && slices.Contains([]string{"activity.go", "activity_engine.go", "activity_reward.go"}, base)
			for _, imp := range f.Imports {
				name, err := strconv.Unquote(imp.Path.Value)
				require.NoError(t, err)
				if dir == "internal/operation" {
					assert.NotContains(t, strings.Split(name, "/")[0], ".", "领域契约只依赖标准库：%s", path)
				}
				if core {
					for _, layer := range []string{"/service/", "/controller", "/middleware", "/pkg/modelclient", "gin-gonic/"} {
						assert.NotContains(t, name, layer, "%s", path)
					}
				}
			}
			if dir == "model" && (base == "point.go" || base == "point_ledger.go") {
				continue
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if core {
					switch v := n.(type) {
					case *ast.Ident:
						if strings.HasPrefix(v.Name, "Director") || strings.HasPrefix(v.Name, "CreativeModel") {
							t.Errorf("%s 规则核心不得直接访问创作对象 %s", fs.Position(v.Pos()), v.Name)
						}
					case *ast.BasicLit:
						if v.Kind == token.STRING && (strings.Contains(v.Value, "director_") || strings.Contains(v.Value, "canvas_node_record")) {
							t.Errorf("%s 规则核心不得查询创作表", fs.Position(v.Pos()))
						}
					}
				}
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || !slices.Contains([]string{"Create", "CreateInBatches", "Save", "Update", "UpdateColumn", "UpdateColumns", "Updates", "Delete", "Exec"}, sel.Sel.Name) {
					return true
				}
				// 仅拦截显式账本类型或表名。变量别名和动态拼接仍需代码评审。
				ast.Inspect(call, func(part ast.Node) bool {
					switch v := part.(type) {
					case *ast.Ident:
						if slices.Contains([]string{"PointBatch", "PointRecord", "PointFlow", "PointAccount"}, v.Name) {
							t.Errorf("%s 越过积分服务写 %s", fs.Position(v.Pos()), v.Name)
						}
					case *ast.BasicLit:
						if v.Kind == token.STRING {
							for _, table := range []string{"point_account_info", "point_flow", "point_batch_info", "point_record"} {
								if strings.Contains(strings.ToLower(v.Value), table) && !strings.Contains(v.Value, "point_record_id") {
									t.Errorf("%s 直接写积分表 %s", fs.Position(v.Pos()), table)
								}
							}
						}
					}
					return true
				})
				return true
			})
		}
	}
}
