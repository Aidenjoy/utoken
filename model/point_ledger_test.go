package model

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

// ledgerDB 使用临时 SQLite 或固定回环测试库，绝不读取 SQL_DSN。
func ledgerDB(t *testing.T) {
	old, ready, node := DB, pointsReady, pointIDs.node
	dial := gorm.Dialector(sqlite.Open(t.TempDir() + "/ledger.db?_pragma=busy_timeout(10000)"))
	if pw := os.Getenv("YH_TEST_MYSQL_PASSWORD"); pw != "" {
		dial = mysql.Open("yhtest:" + pw + "@tcp(127.0.0.1:39367)/yh_operation_test?parseTime=true")
		common.SetDatabaseTypes(common.DatabaseTypeMySQL, common.DatabaseTypeMySQL)
	}
	db, err := gorm.Open(dial, &gorm.Config{})
	require.NoError(t, err)
	DB = db
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() {
		conn.Close()
		DB = old
		pointsReady = ready
		pointIDs.node = node
		common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	})
	if os.Getenv("YH_CHILD") != "" {
		pointsReady = true
		pointIDs.node, _ = strconv.ParseInt(os.Getenv("YH_CHILD"), 10, 64)
		return
	}
	require.NoError(t, db.AutoMigrate(&User{}, &UtokenBinding{}))
	require.NoError(t, InitPoints())
}

// TestPointLedger 校验幂等、批次分配、回滚、余额上界与账户隔离。
func TestPointLedger(t *testing.T) {
	ledgerDB(t)
	user := User{Username: fmt.Sprint("ledger", time.Now().UnixNano())}
	require.NoError(t, user.Insert())
	other := User{Username: user.Username + "b"}
	require.NoError(t, other.Insert())
	run := func(cmd PointCommand, balance int64) PointResult {
		r, e := ApplyPoints(context.Background(), user.Id, user.Id, cmd)
		require.NoError(t, e)
		assert.Equal(t, balance, r.Balance)
		return r
	}
	read := PointCommand{Action: "history"}
	run(read, 0)
	grant := PointCommand{Action: "grant", Amount: 100, RequestKey: "g"}
	first := run(grant, 100)
	// 新注册不能接管同一 ID 已有的积分，原用户的重放仍可命中原流水。
	require.Error(t, ledgerOn(DB).Initialize(user.Id, "system"))
	assert.Equal(t, first.Entry.ID, run(grant, 100).Entry.ID)
	grant.Amount = 90
	_, err := ApplyPoints(context.Background(), user.Id, user.Id, grant)
	require.ErrorIs(t, err, ErrPointConflict)
	limited := PointCommand{Action: "grant", Amount: 50, RequestKey: "limited", ExpiresAt: time.Now().Unix() + 600}
	run(limited, 150)
	debit := run(PointCommand{Action: "debit", Amount: 60, RequestKey: "d"}, 90)
	require.NoError(t, DB.Model(&PointBatch{}).Where("user_id=? AND expires_at>0", user.Id).Update("expires_at", 1).Error)
	refund := PointCommand{Action: "refund", RequestKey: "refund", DebitRecordID: debit.Entry.ID}
	run(refund, 100)
	run(refund, 100)
	refund.RequestKey = "again"
	_, err = ApplyPoints(context.Background(), user.Id, user.Id, refund)
	require.ErrorIs(t, err, ErrPointConflict)
	_, err = ApplyPoints(context.Background(), other.Id, other.Id, refund)
	require.ErrorIs(t, err, ErrPointInput)
	limited.RequestKey = "next"
	run(limited, 150)
	require.NoError(t, DB.Model(&PointBatch{}).Where("user_id=? AND expires_at>0", user.Id).Update("expires_at", 1).Error)
	hist := run(read, 100)
	require.Len(t, hist.History, 6)
	assert.Equal(t, "expire", hist.History[0].Action)
	grant.RequestKey = "overflow"
	grant.Amount = math.MaxInt64
	_, err = ApplyPoints(context.Background(), user.Id, user.Id, grant)
	require.ErrorIs(t, err, ErrPointBalance)
	// 在账户与批次变更后注入流水失败，验证原键可重试。
	require.NoError(t, DB.Callback().Create().Before("gorm:create").Register("test:fail_flow", func(tx *gorm.DB) {
		if tx.Statement.Table == "point_flow" {
			tx.AddError(ErrDatabase)
		}
	}))
	grant.RequestKey = "rollback"
	grant.Amount = 1
	_, err = ApplyPoints(context.Background(), user.Id, user.Id, grant)
	require.ErrorIs(t, err, ErrDatabase)
	require.NoError(t, DB.Callback().Create().Remove("test:fail_flow"))
	run(read, 100)
	run(grant, 101)
	var total int64
	require.NoError(t, DB.Model(&PointFlow{}).Joins("JOIN point_record r ON r.id=point_flow.point_record_id").Where("r.user_id=?", user.Id).Select("SUM(point_flow.delta)").Scan(&total).Error)
	assert.EqualValues(t, 101, total)
}

// TestPointCompetition 多连接争抢余额；MySQL 另起独立进程争抢同一账户。
func TestPointCompetition(t *testing.T) {
	ledgerDB(t)
	ctx := context.Background()
	if child := os.Getenv("YH_CHILD"); child != "" {
		uid, err := strconv.Atoi(os.Getenv("YH_UID"))
		require.NoError(t, err)
		_, err = ApplyPoints(ctx, uid, uid, PointCommand{Action: "debit", Amount: 15, RequestKey: "process" + child})
		if err != nil {
			require.ErrorIs(t, err, ErrPointBalance)
		}
		return
	}
	u := User{Username: fmt.Sprint("race", time.Now().UnixNano())}
	require.NoError(t, u.Insert())
	for _, action := range []string{"grant", "debit"} {
		ch := make(chan error, 4)
		for i := range 4 {
			go func() {
				cmd := PointCommand{Action: action, Amount: 100, RequestKey: "same"}
				if action == "debit" {
					cmd.Amount = 80
					cmd.RequestKey = fmt.Sprint("d", i)
				}
				_, e := ApplyPoints(ctx, u.Id, u.Id, cmd)
				ch <- e
			}()
		}
		failed := 0
		for range 4 {
			if err := <-ch; err != nil {
				require.ErrorIs(t, err, ErrPointBalance)
				failed++
			}
		}
		if action == "grant" {
			assert.Zero(t, failed)
		} else {
			assert.Equal(t, 3, failed)
		}
	}
	expected := int64(20)
	if os.Getenv("YH_TEST_MYSQL_PASSWORD") != "" {
		var children []*exec.Cmd
		for i := 1; i <= 2; i++ {
			cmd := exec.Command(os.Args[0], "-test.run=^TestPointCompetition$")
			cmd.Env = append(os.Environ(), fmt.Sprint("YH_CHILD=", i), fmt.Sprint("YH_UID=", u.Id))
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			require.NoError(t, cmd.Start())
			children = append(children, cmd)
		}
		for _, cmd := range children {
			require.NoError(t, cmd.Wait())
		}
		expected = 5
	}
	result, e := ApplyPoints(ctx, u.Id, u.Id, PointCommand{Action: "balance"})
	require.NoError(t, e)
	assert.Equal(t, expected, result.Balance)
}

// TestOperationBootstrap 只允许准确绑定的一个用户成为首个可登录超管。
func TestOperationBootstrap(t *testing.T) {
	t.Setenv("YH_TEST_MYSQL_PASSWORD", "")
	ledgerDB(t)
	require.NoError(t, DB.AutoMigrate(&OperationAudit{}))
	for i := 1; i <= 2; i++ {
		u := User{Username: fmt.Sprint("u", i)}
		require.NoError(t, u.Insert())
		_, err := BindLocalUserToUtoken(u.Id, int64(i+10), u.Username)
		require.NoError(t, err)
	}
	require.Error(t, BootstrapOperationRoot(1, 12))
	require.NoError(t, BootstrapOperationRoot(1, 11))
	require.Error(t, BootstrapOperationRoot(2, 12))
	user, err := GetUserById(1, false)
	require.NoError(t, err)
	assert.Equal(t, 100, user.Role)
}
