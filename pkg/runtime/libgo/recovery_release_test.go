package libgo

import (
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestReleaseKeptForRecovery checks a memory check of a strict pass of a Document that keeps a recovery
// memo and a checkpoint for its recovery pass (spec/runtime/parsing.md#memory-limit). Where the count
// passes the limit only with the recovery memo, that alone goes, and the recovery pass stays possible.
// Where it passes the limit without it too, the same check releases the checkpoint: the memory stop of
// the recovery pass has as Used the count just before that release, without the recovery memo, and as
// Requested the rise of the count that the check found, the memo included, since the previous check. The
// strict pass goes on with the count of a parse that keeps nothing, records no later checkpoint, and
// ends the parse with that stop when it fails.
func TestReleaseKeptForRecovery(t *testing.T) {
	const memo = 100 * ptrBytes
	for _, joint := range []bool{false, true} {
		d := &documentState{recovers: true, recovery: &documentRecovery{}}
		c := newBudgetControl(sxirruntime.Limits{Memory: 1 << 30})
		p := &Parser{Document: d}
		p.setControl(c)
		c.attachMemory(p)
		c.Check()
		alone := c.memoryUsed()

		d.recovery.memo.memBytes = memo
		d.recovery.kids = make([]*valueimpl.Node, 0, 100) // an empty stack, which counts nothing
		d.armRelease(parseOptions{control: c})
		c.retained = d.retainedBesides(false)
		p.ckpt = checkpoints{ck: &streamCheckpoint{}, mode: checkpointRecord}
		if got := c.memoryUsed(); got != alone+memo {
			t.Fatalf("before the first commit point the count is %d, want %d", got, alone+memo)
		}
		p.Pos = 10
		p.Checkpoint(1, false, nil, true)
		full := c.memoryUsed()
		if want := alone + memo + p.bytesOf(p.ckpt.ck); full != want {
			t.Fatalf("the count with the checkpoint is %d, want %d", full, want)
		}
		c.limits.Memory = full - memo
		if joint {
			c.limits.Memory--
		}
		c.Check()

		if !joint {
			if d.recovery.memo.memBytes != 0 || d.recovery.kids != nil || p.ckpt.ck == nil || p.ckpt.stop != nil || c.memoryUsed() != full-memo {
				t.Errorf("within the limit without the recovery memo: kept %+v, checkpoint %+v, count %d of %d", d.recovery, p.ckpt, c.memoryUsed(), full)
			}
			continue
		}
		if d.recovery.memo.memBytes != 0 || d.recovery.kids != nil || p.ckpt.ck != nil || c.memoryUsed() != alone || c.memSeen != alone {
			t.Errorf("past the limit without the recovery memo: kept %+v, checkpoint %+v, count %d, seen %d, want %d", d.recovery, p.ckpt, c.memoryUsed(), c.memSeen, alone)
		}
		p.CheckpointItem(nil)
		p.CheckpointSlot(nil)
		p.Checkpoint(2, false, nil, true)
		if c.Check(); p.ckpt.ck != nil {
			t.Error("a commit point after the release records a checkpoint")
		}
		stop := func() (err error) {
			defer func() { err = recover().(fatal).err }()
			c.endStrictPass(p)
			return nil
		}()
		want := sxirruntime.LimitError{Kind: sxirruntime.LimitMemory, Limit: full - memo - 1, Used: full - memo, Requested: full - alone}
		if e, ok := stop.(*sxirruntime.LimitError); !ok || *e != want {
			t.Errorf("the strict pass that fails ends the parse with %+v, want %+v", stop, want)
		}
	}
}
