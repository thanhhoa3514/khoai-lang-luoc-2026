package inventory_test

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/goleak"

	"github.com/goodneighbors/backend/internal/inventory"
	"github.com/goodneighbors/backend/internal/platform"
	"github.com/goodneighbors/backend/internal/store/dbgen"
	"github.com/goodneighbors/backend/internal/testutil"
)

func newUser(ctx context.Context, t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	q := dbgen.New(pool)
	acc, err := q.CreateAccount(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.EnsureWallets(ctx, dbgen.EnsureWalletsParams{UserID: acc.ID, ItemTypes: inventory.ItemTypes}); err != nil {
		t.Fatal(err)
	}
	return acc.ID
}

func apply(ctx context.Context, pool *pgxpool.Pool, uid uuid.UUID, ops ...inventory.Op) (map[string]int32, error) {
	var bal map[string]int32
	err := platform.InTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		_, bal, err = inventory.ApplyOps(ctx, tx, uid, ops)
		return err
	})
	return bal, err
}

func op(item string, delta int32, reason string) inventory.Op {
	return inventory.Op{RequestID: uuid.Must(uuid.NewV7()), ItemType: item, Delta: delta, Reason: reason, Source: "offline_sync"}
}

func TestInventory(t *testing.T) {
	pool := testutil.StartPostgres(t)
	ctx := context.Background()

	t.Run("replay cùng lô chỉ áp dụng 1 lần", func(t *testing.T) {
		uid := newUser(ctx, t, pool)
		batch := []inventory.Op{op("hint", 10, "reward"), op("hint", -3, "use")}
		for range 3 {
			bal, err := apply(ctx, pool, uid, batch...)
			if err != nil {
				t.Fatal(err)
			}
			if bal["hint"] != 7 {
				t.Fatalf("hint = %d, muốn 7", bal["hint"])
			}
		}
	})

	t.Run("thiếu số dư thì tha thứ, không âm", func(t *testing.T) {
		uid := newUser(ctx, t, pool)
		bal, err := apply(ctx, pool, uid, op("smart_pencil", 1, "reward"), op("smart_pencil", -1, "use"), op("smart_pencil", -1, "use"))
		if err != nil {
			t.Fatal(err)
		}
		if bal["smart_pencil"] != 0 {
			t.Fatalf("smart_pencil = %d, muốn 0", bal["smart_pencil"])
		}
	})

	t.Run("50 goroutine cùng tiêu một ví", func(t *testing.T) {
		defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
		uid := newUser(ctx, t, pool)
		if _, err := apply(ctx, pool, uid, op("hint", 10, "reward")); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		errs := make(chan error, 50)
		for range 50 {
			wg.Go(func() {
				if _, err := apply(ctx, pool, uid, op("hint", -1, "use")); err != nil {
					errs <- err
				}
			})
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Errorf("apply: %v", err)
		}
		var balance, applied, forgiven int32
		err := pool.QueryRow(ctx, `
			SELECT w.balance,
			       (SELECT count(*) FROM t_inventory_ledger WHERE user_id = $1 AND delta = -1 AND delta_applied = -1),
			       (SELECT count(*) FROM t_inventory_ledger WHERE user_id = $1 AND delta = -1 AND delta_applied = 0)
			FROM t_inventory_wallet w WHERE w.user_id = $1 AND w.item_type = 'hint'`, uid).Scan(&balance, &applied, &forgiven)
		if err != nil {
			t.Fatal(err)
		}
		if balance != 0 || applied != 10 || forgiven != 40 {
			t.Fatalf("balance=%d applied=%d forgiven=%d; muốn 0/10/40", balance, applied, forgiven)
		}
	})

	t.Run("item lạ bị từ chối", func(t *testing.T) {
		uid := newUser(ctx, t, pool)
		if _, err := apply(ctx, pool, uid, op("diamond", 1, "reward")); err == nil {
			t.Fatal("muốn lỗi ErrUnknownItem")
		}
	})
}
