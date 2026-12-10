package model

import (
	"errors"
	"testing"

	"github.com/QuantumNous/new-api/common"
)

func resetUtokenState(t *testing.T) {
	t.Helper()
	if err := DB.Exec("DELETE FROM utoken_bindings").Error; err != nil {
		t.Fatalf("清空绑定表失败: %v", err)
	}
	if err := DB.Exec("DELETE FROM users").Error; err != nil {
		t.Fatalf("清空用户表失败: %v", err)
	}
}

func newLocalUser(t *testing.T, username string) *User {
	t.Helper()
	user := &User{
		Username:    username,
		Password:    UnusablePasswordHash(),
		DisplayName: username,
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
	}
	if err := DB.Create(user).Error; err != nil {
		t.Fatalf("创建本地用户失败: %v", err)
	}
	return user
}

// 重复解析同一原站身份必须始终返回同一本地用户。
func TestResolveLocalUserForUtokenIsIdempotent(t *testing.T) {
	resetUtokenState(t)

	first, err := ResolveLocalUserForUtoken(42, "alice", "Alice")
	if err != nil {
		t.Fatalf("首次解析失败: %v", err)
	}
	for i := 0; i < 3; i++ {
		again, err := ResolveLocalUserForUtoken(42, "alice", "Alice")
		if err != nil {
			t.Fatalf("第 %d 次解析失败: %v", i+2, err)
		}
		if again.Id != first.Id {
			t.Fatalf("重复解析必须返回同一本地用户: %d != %d", again.Id, first.Id)
		}
	}

	var users, bindings int64
	if err = DB.Model(&User{}).Count(&users).Error; err != nil {
		t.Fatalf("统计用户失败: %v", err)
	}
	if err = DB.Model(&UtokenBinding{}).Count(&bindings).Error; err != nil {
		t.Fatalf("统计绑定失败: %v", err)
	}
	if users != 1 || bindings != 1 {
		t.Fatalf("应只有 1 个用户与 1 条绑定，实际 %d / %d", users, bindings)
	}
}

// 新身份不得复用既有用户名，也不得挂到既有历史账号上。
func TestResolveLocalUserForUtokenNeverReusesExistingUsername(t *testing.T) {
	resetUtokenState(t)
	legacy := newLocalUser(t, "utoken_42")

	created, err := ResolveLocalUserForUtoken(42, "alice", "Alice")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if created.Id == legacy.Id {
		t.Fatal("不得把新原站身份绑定到同名历史账号")
	}
	if created.Username == legacy.Username {
		t.Fatal("不得复用既有用户名")
	}
}

// 运维显式绑定后，登录必须命中原有的本地历史用户，历史数据归属不变。
func TestBindLocalUserToUtokenKeepsHistoryOwnership(t *testing.T) {
	resetUtokenState(t)
	legacy := newLocalUser(t, "legacy-owner")

	binding, err := BindLocalUserToUtoken(legacy.Id, 99, "upstream-name")
	if err != nil {
		t.Fatalf("显式绑定失败: %v", err)
	}
	if binding.LocalUserID != legacy.Id || binding.UtokenUserID != 99 {
		t.Fatalf("绑定内容不正确: %+v", binding)
	}

	resolved, err := ResolveLocalUserForUtoken(99, "upstream-name", "Upstream")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if resolved.Id != legacy.Id {
		t.Fatalf("绑定后登录必须命中原有历史用户: %d != %d", resolved.Id, legacy.Id)
	}
	if resolved.Username != "legacy-owner" {
		t.Fatalf("历史用户名不得被改动: %q", resolved.Username)
	}
}

// 任一侧重复绑定都必须失败，且不得覆盖既有绑定。
func TestBindLocalUserToUtokenRejectsDoubleBinding(t *testing.T) {
	resetUtokenState(t)
	first := newLocalUser(t, "first")
	second := newLocalUser(t, "second")

	if _, err := BindLocalUserToUtoken(first.Id, 100, ""); err != nil {
		t.Fatalf("首次绑定应成功: %v", err)
	}

	if _, err := BindLocalUserToUtoken(first.Id, 200, ""); !errors.Is(err, ErrUtokenAlreadyBound) {
		t.Fatalf("本地用户重复绑定应失败，实际: %v", err)
	}
	if _, err := BindLocalUserToUtoken(second.Id, 100, ""); !errors.Is(err, ErrUtokenAlreadyBound) {
		t.Fatalf("原站用户重复绑定应失败，实际: %v", err)
	}

	binding, err := GetUtokenBindingByLocalUserID(first.Id)
	if err != nil {
		t.Fatalf("读取绑定失败: %v", err)
	}
	if binding.UtokenUserID != 100 {
		t.Fatalf("既有绑定被覆盖: %+v", binding)
	}
	if _, err = GetUtokenBindingByLocalUserID(second.Id); err == nil {
		t.Fatal("第二个本地用户不应被绑定")
	}
}

// 绑定不存在的本地用户必须失败。
func TestBindLocalUserToUtokenRejectsUnknownLocalUser(t *testing.T) {
	resetUtokenState(t)
	if _, err := BindLocalUserToUtoken(9999, 100, ""); err == nil {
		t.Fatal("绑定不存在的本地用户应失败")
	}
}

// 占位口令永远无法通过任何本地口令校验。
func TestUnusablePasswordHashNeverValidates(t *testing.T) {
	hash := UnusablePasswordHash()
	if hash == "" {
		t.Fatal("占位口令不应为空")
	}
	if common.ValidatePasswordAndHash("", hash) {
		t.Fatal("空口令不得通过校验")
	}
	if common.ValidatePasswordAndHash("password", hash) {
		t.Fatal("任意口令都不得通过校验")
	}
	if common.ValidatePasswordAndHash(hash, hash) {
		t.Fatal("占位值自身不得通过校验")
	}
}
