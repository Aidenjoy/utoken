package model

import (
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCanvasDirectoryPermissions(t *testing.T) {
	canvasLedgerFixture(t)
	ctx := t.Context()
	require.NoError(t, prepareTables(&CompatRequest{}, &Option{}))
	root := User{Username: "supervisor", Role: common.RoleRootUser}
	require.NoError(t, root.Insert())
	cfg, err := ReadCanvasAccess(DB)
	require.NoError(t, err)
	cfg.Roles = append(cfg.Roles, CanvasRole{ID: "finance", Name: "财务", Permissions: []string{"usage", "accounts"}})
	require.NoError(t, SaveCanvasAccess(ctx, root.Id, cfg))
	require.ErrorIs(t, SaveCanvasAccess(ctx, root.Id, cfg), ErrRevision)
	cfg, err = ReadCanvasAccess(DB)
	require.NoError(t, err)
	cfg.Dictionaries[3].Items[0].Value = "篡改来源"
	require.ErrorIs(t, SaveCanvasAccess(ctx, root.Id, cfg), ErrPointInput)
	cfg, err = ReadCanvasAccess(DB)
	require.NoError(t, err)
	assert.Equal(t, "注册礼", cfg.Dictionaries[3].Items[0].Value)
	const pass = "test-only-pass123"
	require.NoError(t, ManageCanvasUsers(ctx, root.Id, CanvasUserAction{Action: "create", Username: "reported", Password: pass, Role: 10, Roles: []string{"finance"}}))
	admin, err := VerifyLocalAccount(ctx, "reported", pass)
	require.NoError(t, err)
	perms, err := EffectiveCanvasPermissions(DB, admin.Id, admin.Role)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"accounts", "usage"}, perms.Permissions)
	cfg.Menus[0].Enabled = false
	require.NoError(t, SaveCanvasAccess(ctx, root.Id, cfg))
	perms, err = EffectiveCanvasPermissions(DB, admin.Id, admin.Role)
	require.NoError(t, err)
	assert.Equal(t, []string{"accounts"}, perms.Permissions)
	cfg.Revision++
	cfg.Menus = cfg.Menus[2:]
	require.NoError(t, SaveCanvasAccess(ctx, root.Id, cfg))
	perms, err = EffectiveCanvasPermissions(DB, admin.Id, admin.Role)
	require.NoError(t, err)
	assert.Empty(t, perms.Permissions)
	cfg.Revision++
	cfg.Roles = cfg.Roles[:3]
	require.ErrorIs(t, SaveCanvasAccess(ctx, root.Id, cfg), ErrPointConflict)
	require.NoError(t, ManageCanvasUsers(ctx, root.Id, CanvasUserAction{Action: "roles", IDs: []int{admin.Id}, Role: 10, Roles: []string{}}))
	perms, err = EffectiveCanvasPermissions(DB, admin.Id, admin.Role)
	require.NoError(t, err)
	assert.Empty(t, perms.Permissions)
	require.NoError(t, ManageCanvasUsers(ctx, root.Id, CanvasUserAction{Action: "create", Username: "operator1", Password: pass, Role: 5}))
	op, err := VerifyLocalAccount(ctx, "operator1", pass)
	require.NoError(t, err)
	cmd := CanvasUserAction{Action: "create", Username: "managed1", Password: pass, Role: 5}
	require.ErrorIs(t, ManageCanvasUsers(ctx, op.Id, cmd), ErrCanvasForbidden)
	cmd.Role = 1
	require.NoError(t, ManageCanvasUsers(ctx, op.Id, cmd))
	member, err := VerifyLocalAccount(ctx, "managed1", pass)
	require.NoError(t, err)
	ids := []int{member.Id}
	require.ErrorIs(t, ManageCanvasUsers(ctx, op.Id, CanvasUserAction{Action: "delete", IDs: ids}), ErrPointConflict)
	require.NoError(t, ManageCanvasUsers(ctx, root.Id, CanvasUserAction{Action: "edit", Username: "managednew", IDs: ids, Role: 1}))
	bind := CanvasUserAction{Action: "bind", IDs: ids, Email: "Managed@example.invalid"}
	require.ErrorIs(t, ManageCanvasUsers(ctx, op.Id, bind), ErrCanvasForbidden)
	require.NoError(t, ManageCanvasUsers(ctx, root.Id, bind))
	require.ErrorIs(t, ManageCanvasUsers(ctx, root.Id, bind), ErrPointConflict)
	member, err = VerifyLocalAccount(ctx, "managed@example.invalid", pass)
	require.NoError(t, err)
	assert.Equal(t, "managednew", member.Username)
	require.ErrorIs(t, ManageCanvasUsers(ctx, op.Id, CanvasUserAction{Action: "status", IDs: []int{member.Id, admin.Id}, Status: 2}), ErrCanvasForbidden)
	require.NoError(t, ManageCanvasUsers(ctx, root.Id, CanvasUserAction{Action: "roles", IDs: ids, Role: 5, Roles: []string{"operator"}}))
	q := CanvasAdminFilter{Username: "agedn", Email: bind.Email, Status: "1", Page: 1, PageSize: 1}
	list, err := CanvasDirectory(ctx, q)
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	assert.Equal(t, []string{"operator"}, list.Items[0].Roles)
	require.ErrorIs(t, ManageCanvasUsers(ctx, op.Id, CanvasUserAction{Action: "status", IDs: ids, Status: 2}), ErrCanvasForbidden)
	require.NoError(t, ManageCanvasUsers(ctx, root.Id, CanvasUserAction{Action: "status", IDs: []int{op.Id, member.Id}, Status: 2}))
	_, err = VerifyLocalAccount(ctx, "managednew", pass)
	require.Error(t, err)
	b, err := ReadCanvasBenefits(DB)
	require.NoError(t, err)
	b.RegisterEnabled = false
	require.NoError(t, SaveCanvasBenefits(ctx, root.Id, b))
	cmd.Username = "removable"
	require.NoError(t, ManageCanvasUsers(ctx, root.Id, cmd))
	ghost, err := VerifyLocalAccount(ctx, cmd.Username, pass)
	require.NoError(t, err)
	require.NoError(t, ManageCanvasUsers(ctx, root.Id, CanvasUserAction{Action: "delete", IDs: []int{ghost.Id}}))
	list, err = CanvasDirectory(ctx, CanvasAdminFilter{Status: "4", Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	assert.True(t, list.Items[0].Deleted)
	var audit []OperationAudit
	require.NoError(t, DB.Where("action=?", "user.bind").Find(&audit).Error)
	require.Len(t, audit, 1)
	raw, err := common.Marshal(audit)
	require.NoError(t, err)
	assert.NotContains(t, strings.ToLower(string(raw)), "managed@")
	assert.NotContains(t, string(raw), pass)
}

func TestCanvasMailBinding(t *testing.T) {
	_, now := canvasLedgerFixture(t)
	ctx := t.Context()
	const email = "customer@example.invalid"
	const pass = "signup-pass-123"
	const token = "test-reset-token-with-enough-length"
	send, err := IssueCanvasCode(ctx, email, "reset", token)
	require.NoError(t, err)
	assert.False(t, send)
	send, err = IssueCanvasCode(ctx, email, "register", "345678")
	require.NoError(t, err)
	require.True(t, send)
	_, err = IssueCanvasCode(ctx, email, "register", "345679")
	require.ErrorIs(t, err, ErrPointConflict)
	r := CanvasRegistration{Email: email, Code: "000000"}
	_, err = CreateLocalAccount(ctx, "firstuser", pass, r)
	require.ErrorIs(t, err, ErrInvalidCredentials)
	r.Code = "345678"
	u, err := CreateLocalAccount(ctx, "firstuser", pass, r)
	require.NoError(t, err)
	assert.Equal(t, email, u.Email)
	_, err = CreateLocalAccount(ctx, "seconduser", pass, r)
	require.ErrorIs(t, err, ErrInvalidCredentials)
	send, err = IssueCanvasCode(ctx, email, "reset", token)
	require.NoError(t, err)
	assert.True(t, send)
	_, err = ResetCanvasPassword(ctx, email, token+"0")
	require.ErrorIs(t, err, ErrPointInput)
	newPass, err := ResetCanvasPassword(ctx, email, token)
	require.NoError(t, err)
	_, err = ResetCanvasPassword(ctx, email, token)
	require.ErrorIs(t, err, ErrPointInput)
	_, err = VerifyLocalAccount(ctx, email, pass)
	require.ErrorIs(t, err, ErrInvalidCredentials)
	user, err := VerifyLocalAccount(ctx, email, newPass)
	require.NoError(t, err)
	assert.Equal(t, u.Id, user.Id)
	*now = now.Add(time.Minute)
	_, err = IssueCanvasCode(ctx, email, "reset", token+"2")
	require.NoError(t, err)
	*now = now.Add(time.Hour)
	_, err = ResetCanvasPassword(ctx, email, token+"2")
	require.ErrorIs(t, err, ErrPointInput)
}

func TestCanvasAccessChangeCeiling(t *testing.T) {
	canvasLedgerFixture(t)
	ctx := t.Context()
	root := User{Username: "policy_root", Role: common.RoleRootUser}
	admin := User{Username: "policy_admin", Role: common.RoleAdminUser}
	require.NoError(t, root.Insert())
	require.NoError(t, admin.Insert())
	cfg, err := ReadCanvasAccess(DB)
	require.NoError(t, err)
	cfg.Roles[2].Permissions = []string{"access", "access.write"}
	require.NoError(t, SaveCanvasAccess(ctx, root.Id, cfg))
	cfg, err = ReadCanvasAccess(DB)
	require.NoError(t, err)
	cfg.Roles[2].Permissions = append(cfg.Roles[2].Permissions, "accounts")
	require.ErrorIs(t, SaveCanvasAccess(ctx, admin.Id, cfg), ErrCanvasForbidden)
	cfg.Roles[2].Permissions = []string{"access"}
	require.NoError(t, SaveCanvasAccess(ctx, admin.Id, cfg))
	cfg, err = ReadCanvasAccess(DB)
	require.NoError(t, err)
	cfg.Roles[2].Permissions = append(cfg.Roles[2].Permissions, "access.write")
	require.ErrorIs(t, SaveCanvasAccess(ctx, admin.Id, cfg), ErrCanvasForbidden)
	grants, err := EffectiveCanvasPermissions(DB, admin.Id, admin.Role)
	require.NoError(t, err)
	assert.Equal(t, []string{"access"}, grants.Permissions)
}
