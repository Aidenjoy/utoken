package model

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAccountLifecycle(t *testing.T) {
	root, other, _ := activityFixture(t)
	ctx := context.Background()
	require.NoError(t, InitAccounts())
	p, err := AccountSettings()
	require.NoError(t, err)
	if p.Revision == 1 {
		assert.True(t, p.Legacy)
		assert.False(t, p.Register)
	}
	in := AccountInput{Username: fmt.Sprint("fixture_", root.Id), Email: fmt.Sprintf("user%d@example.test", root.Id), Password: "test-only-account-pass", Accept: true}
	var code string
	send := func(address, purpose, value string) error {
		assert.Equal(t, in.Email, address)
		code = value
		return nil
	}
	ip := fmt.Sprint(root.Id)
	if !p.Register {
		require.Error(t, IssueAccountCode(ctx, 0, "register", in.Email, ip, send))
	}
	p.Local, p.Register, p.Public = true, true, true
	p.Terms, p.Privacy = "sample", "sample"
	p.Rate, p.Attempts = 20, 2
	change := AccountChange{AccountPolicy: p, Reason: "test", Confirm: true, RequestID: root.Username + "allow"}
	require.Error(t, ChangeAccount(ctx, other, "policy", change, true))
	require.Error(t, ChangeAccount(ctx, root, "policy", change, false))
	change.Legacy = false
	require.Error(t, ChangeAccount(ctx, root, "policy", change, true))
	change.Legacy = true
	require.NoError(t, ChangeAccount(ctx, root, "policy", change, true))
	require.NoError(t, IssueAccountCode(ctx, 0, "register", in.Email, ip, send))
	require.Len(t, code, 6)
	in.Code = "invalid"
	for range 2 {
		_, _, err := SetAccountPassword(ctx, "register", 0, in, ip, "browser")
		require.Error(t, err)
	}
	in.Code = code
	_, _, err = SetAccountPassword(ctx, "register", 0, in, ip, "browser")
	require.Error(t, err)
	require.NoError(t, IssueAccountCode(ctx, 0, "register", in.Email, ip, send))
	in.Code = code
	in.Invite = "invalid"
	_, _, err = SetAccountPassword(ctx, "register", 0, in, ip, "browser")
	require.Error(t, err)
	var count int64
	require.NoError(t, DB.Model(&User{}).Where("email=?", in.Email).Count(&count).Error)
	assert.Zero(t, count)
	in.Invite = ""
	require.NoError(t, IssueAccountCode(ctx, 0, "register", in.Email, ip, send))
	in.Code = code
	user, token, err := SetAccountPassword(ctx, "register", 0, in, ip, "browser")
	require.NoError(t, err)
	assert.True(t, SessionActive(user.Id, token))
	assert.False(t, SessionActive(other.Id, token))
	assert.NotEqual(t, in.Password, user.Password)
	var events []ActivityEvent
	require.NoError(t, DB.Where("user_id=?", user.Id).Find(&events).Error)
	require.Len(t, events, 1)
	assert.Zero(t, events[0].PreviousLogin)
	_, _, err = SetAccountPassword(ctx, "register", 0, in, ip, "browser")
	require.Error(t, err)
	// 同名新注册不能覆盖旧账户。关闭注册后，旧凭证继续有效。
	conflict := in
	conflict.Email = fmt.Sprintf("conflict%d@example.test", root.Id)
	require.NoError(t, IssueAccountCode(ctx, 0, "register", conflict.Email, ip, func(_, _, code string) error { conflict.Code = code; return nil }))
	_, _, err = SetAccountPassword(ctx, "register", 0, conflict, ip, "device")
	require.Error(t, err)
	change.Register = false
	change.Revision++
	change.RequestID = root.Username + "close"
	require.NoError(t, ChangeAccount(ctx, root, "policy", change, true))
	require.Error(t, IssueAccountCode(ctx, 0, "register", in.Email, ip, send))
	in.Username = in.Email
	local, otherToken, err := LoginAccount(ctx, in, ip, "other device")
	require.NoError(t, err)
	assert.Equal(t, user.Id, local.Id)
	require.NotEqual(t, token, otherToken)
	view, err := LookupAccount(ctx, user.Id)
	require.NoError(t, err)
	assert.True(t, view.Verified)
	assert.False(t, view.Legacy)
	assert.Len(t, view.Sessions, 2)
	raw, err := common.Marshal(view)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), in.Password)
	assert.NotContains(t, string(raw), otherToken)
	assert.NotContains(t, string(raw), in.Email)
	require.NoError(t, IssueAccountCode(ctx, 0, "reset", in.Email, ip, send))
	in.Code = code
	in.Password = "different-test-password"
	_, _, err = SetAccountPassword(ctx, "reset", 0, in, ip, "")
	require.NoError(t, err)
	assert.False(t, SessionActive(user.Id, token))
	assert.False(t, SessionActive(user.Id, otherToken))
	_, _, err = SetAccountPassword(ctx, "reset", 0, in, ip, "")
	require.Error(t, err)
	in.Username = user.Username
	_, token, err = LoginAccount(ctx, in, ip, "new device")
	require.NoError(t, err)
	in.Current = in.Password
	in.Password = "new-credentials-123"
	_, _, err = SetAccountPassword(ctx, "change", user.Id, in, ip, "")
	require.NoError(t, err)
	assert.False(t, SessionActive(user.Id, token))
	change.Rate = 1
	change.Revision++
	change.RequestID = root.Username + "throttle"
	require.NoError(t, ChangeAccount(ctx, root, "policy", change, true))
	bad := in
	bad.Password = "invalid-credentials"
	_, _, err = LoginAccount(ctx, bad, ip, "device")
	require.Error(t, err)
	_, _, err = LoginAccount(ctx, in, "elsewhere", "device")
	require.Error(t, err)
	change.UserID = user.Id
	change.RequestID = root.Username + "disable"
	require.NoError(t, ChangeAccount(ctx, root, "disable", change, true))
	in.Username = in.Email
	_, _, err = LoginAccount(ctx, in, "disabled-device", "new device")
	require.Error(t, err)
}

func TestAccountRateAndExpiry(t *testing.T) {
	root, _, _ := activityFixture(t)
	ctx := context.Background()
	require.NoError(t, InitAccounts())
	p, err := AccountSettings()
	require.NoError(t, err)
	p.Local, p.Rate = true, 1
	p.Register = false
	require.NoError(t, ChangeAccount(ctx, root, "policy", AccountChange{AccountPolicy: p, RequestID: root.Username + "policy", Reason: "test", Confirm: true}, true))
	email := fmt.Sprintf("expiry%d@example.test", root.Id)
	var code string
	send := func(_, _, v string) error { code = v; return nil }
	require.NoError(t, IssueAccountCode(ctx, 0, "reset", email, root.Username, send))
	require.Error(t, IssueAccountCode(ctx, 0, "reset", email, "another", send))
	require.Error(t, IssueAccountCode(ctx, 0, "reset", "other@example.test", root.Username, send))
	require.NoError(t, DB.Model(&AccountCode{}).Where("target=?", accountCodeTarget("reset", email, 0)).Update("expires", time.Now().Unix()-1).Error)
	_, err = consumeAccountCode(ctx, 0, "reset", email, code)
	require.Error(t, err)
}

// TestAccountUpgrade 用回环原站替身验证不可凭错误身份接管，并核对余额和历史绑定。
func TestAccountUpgrade(t *testing.T) {
	root, user, _ := activityFixture(t)
	ctx := context.Background()
	require.NoError(t, InitAccounts())
	p, err := AccountSettings()
	require.NoError(t, err)
	p.Local, p.Legacy, p.Register, p.Rate = true, true, false, 10
	require.NoError(t, ChangeAccount(ctx, root, "policy", AccountChange{AccountPolicy: p, Reason: "test", RequestID: root.Username + "bind", Confirm: true}, true))
	remoteID := int64(10000 + user.Id)
	_, err = BindLocalUserToUtoken(user.Id, remoteID, "member")
	require.NoError(t, err)
	_, err = ApplyPoints(ctx, user.Id, user.Id, PointCommand{Action: "grant", Amount: 37, RequestKey: root.Username + "start"})
	require.NoError(t, err)
	original := common.UtokenBaseURL
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Username, Password string }
		if r.URL.Path != "/api/user/login" || common.DecodeJson(r.Body, &req) != nil || req.Password != "fixture" {
			w.WriteHeader(401)
			return
		}
		id := remoteID
		if req.Username != "member" {
			id++
		}
		fmt.Fprintf(w, `{"success":true,"data":{"id":%d,"username":"member","status":1}}`, id)
	}))
	defer server.Close()
	common.UtokenBaseURL = server.URL
	t.Cleanup(func() { common.UtokenBaseURL = original })
	in := AccountInput{Original: "other", OriginalPassword: "fixture", Username: fmt.Sprint("upgraded_", user.Id), Password: "upgrade-fixture-123", Email: fmt.Sprintf("upgrade%d@example.test", user.Id)}
	token, err := OpenLegacySession(ctx, user.Id, "device")
	require.NoError(t, err)
	send := func(_, _, v string) error { in.Code = v; return nil }
	require.NoError(t, IssueAccountCode(ctx, user.Id, "bind", in.Email, root.Username, send))
	_, _, err = SetAccountPassword(ctx, "bind", user.Id, in, root.Username, "device")
	require.Error(t, err)
	assert.True(t, SessionActive(user.Id, token))
	in.Original = "member"
	require.NoError(t, IssueAccountCode(ctx, user.Id, "bind", in.Email, root.Username, send))
	_, _, err = SetAccountPassword(ctx, "bind", user.Id, in, root.Username, "device")
	require.NoError(t, err)
	assert.False(t, SessionActive(user.Id, token))
	u, _, err := LoginAccount(ctx, in, root.Username, "device")
	require.NoError(t, err)
	assert.Equal(t, user.Id, u.Id)
	assert.Equal(t, user.Username, u.Username)
	bound, err := GetUtokenBindingByLocalUserID(user.Id)
	require.NoError(t, err)
	assert.Equal(t, remoteID, bound.UtokenUserID)
	result, err := ApplyPoints(ctx, user.Id, user.Id, PointCommand{Action: "balance"})
	require.NoError(t, err)
	assert.Equal(t, int64(37), result.Balance)
	var events int64
	require.NoError(t, DB.Model(&ActivityEvent{}).Where("user_id=? AND kind=?", user.Id, "USER_LOGIN").Count(&events).Error)
	assert.Zero(t, events)
}
