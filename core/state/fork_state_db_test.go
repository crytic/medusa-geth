package state

import (
	"bytes"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
)

type forkStorageProvider struct {
	value    common.Hash
	code     []byte
	deployed bool
	imported bool
	revision int
}

func (p *forkStorageProvider) ImportStateObject(common.Address, int) (*uint256.Int, uint64, []byte, *RemoteStateError) {
	return uint256.NewInt(1), 1, p.code, nil
}
func (p *forkStorageProvider) ImportStorageAt(_ common.Address, _ common.Hash, revision int) (common.Hash, *RemoteStorageError) {
	if p.deployed || p.imported {
		return common.Hash{}, &RemoteStorageError{CannotQueryDirtySlot: true}
	}
	p.imported, p.revision = true, revision
	return p.value, nil
}
func (p *forkStorageProvider) MarkSlotWritten(_ common.Address, _ common.Hash, revision int) {
	p.imported, p.revision = true, revision
}
func (p *forkStorageProvider) MarkContractDeployed(common.Address, int) {
	p.deployed = true
}
func (p *forkStorageProvider) NotifyRevertedToSnapshot(revision int) {
	if p.revision > revision {
		p.imported = false
	}
}

func TestForkStateStorageCurrentAndCommitted(t *testing.T) {
	addr, key := common.Address{1}, common.Hash{1}
	original, changed := common.Hash{2}, common.Hash{3}
	provider := &forkStorageProvider{value: original}
	db, err := NewForkedStateDb(types.EmptyRootHash, NewDatabaseForTesting(), provider)
	if err != nil {
		t.Fatal(err)
	}
	check := func(current, committed common.Hash) {
		t.Helper()
		gotCurrent, gotCommitted := db.GetStateAndCommittedState(addr, key)
		if gotCurrent != current || gotCommitted != committed {
			t.Fatalf("storage = (%x, %x), want (%x, %x)", gotCurrent, gotCommitted, current, committed)
		}
	}
	check(original, original)
	check(original, original)
	snapshot := db.Snapshot()
	db.SetState(addr, key, changed)
	check(changed, original)
	db.SetState(addr, key, common.Hash{})
	check(common.Hash{}, original)
	db.RevertToSnapshot(snapshot)
	check(original, original)
	db.SetState(addr, key, changed)
	db.Finalise(params.Rules{IsEIP158: true})
	check(changed, changed)
}

func TestForkStateStorageWriteBeforeRead(t *testing.T) {
	addr, key := common.Address{1}, common.Hash{1}
	original, changed := common.Hash{2}, common.Hash{3}
	provider := &forkStorageProvider{value: original}
	db, err := NewForkedStateDb(types.EmptyRootHash, NewDatabaseForTesting(), provider)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := db.Snapshot()
	db.SetState(addr, key, changed)
	current, committed := db.GetStateAndCommittedState(addr, key)
	if current != changed || committed != original {
		t.Fatalf("storage = (%x, %x), want (%x, %x)", current, committed, changed, original)
	}
	db.RevertToSnapshot(snapshot)
	current, committed = db.GetStateAndCommittedState(addr, key)
	if current != original || committed != original {
		t.Fatalf("reverted storage = (%x, %x), want (%x, %x)", current, committed, original, original)
	}
}

func TestForkStateCodeChangeStorage(t *testing.T) {
	addr, target := common.Address{1}, common.Address{2}
	remote := common.Hash{3}
	for _, tc := range []struct {
		name   string
		reason tracing.CodeChangeReason
		code   []byte
		want   common.Hash
	}{
		{"authorize", tracing.CodeChangeAuthorization, types.AddressToEIP7702Delegation(target), remote},
		{"clear", tracing.CodeChangeAuthorizationClear, nil, remote},
		{"self-delegate", tracing.CodeChangeSetSelfDelegate, types.AddressToEIP7851Delegation(target), remote},
		{"create", tracing.CodeChangeContractCreation, []byte{0}, common.Hash{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := &forkStorageProvider{value: remote}
			db, err := NewForkedStateDb(types.EmptyRootHash, NewDatabaseForTesting(), provider)
			if err != nil {
				t.Fatal(err)
			}
			db.SetCode(addr, tc.code, tc.reason)
			// This slot has never been read locally. Only a new deployment
			// should suppress the lazy read of the authority's remote storage.
			if got := db.GetState(addr, common.Hash{1}); got != tc.want {
				t.Fatalf("storage after code change = %x, want %x", got, tc.want)
			}
		})
	}
}

func TestForkStateSelfDelegationPreservesRemoteStorage(t *testing.T) {
	addr, target := common.Address{1}, common.Address{2}
	provider := &forkStorageProvider{
		code:  types.AddressToEIP7702Delegation(common.Address{3}),
		value: common.Hash{4},
	}
	db, err := NewForkedStateDb(types.EmptyRootHash, NewDatabaseForTesting(), provider)
	if err != nil {
		t.Fatal(err)
	}
	if got := db.GetCode(addr); !bytes.Equal(got, provider.code) {
		t.Fatalf("remote delegation = %x, want %x", got, provider.code)
	}
	// A reverting inner frame must not replace the outer frame's target.
	db.SetPendingDelegation(addr, target)
	snapshot := db.Snapshot()
	db.SetPendingDelegation(addr, common.Address{5})
	db.RevertToSnapshot(snapshot)
	db.ApplyPendingDelegations()
	if got, want := db.GetCode(addr), types.AddressToEIP7851Delegation(target); !bytes.Equal(got, want) {
		t.Fatalf("applied delegation = %x, want %x", got, want)
	}
	// SETSELFDELEGATE updates the existing account. Marking it as a new
	// deployment would hide slots that have not yet been read from the fork.
	current, committed := db.GetStateAndCommittedState(addr, common.Hash{1})
	if current != provider.value || committed != provider.value {
		t.Fatalf("storage after delegation = (%x, %x), want %x for both", current, committed, provider.value)
	}
}

func TestForkTracerViewSuppressesAccessListReads(t *testing.T) {
	addr, key, value := common.Address{1}, common.Hash{1}, common.Hash{2}
	db, err := NewForkedStateDb(types.EmptyRootHash, NewDatabaseForTesting(), &forkStorageProvider{value: value})
	if err != nil {
		t.Fatal(err)
	}
	view := NewTracerView(db)
	// The view must retain fork reads, not silently read the empty local database.
	if got := view.GetBalance(addr); got.Uint64() != 1 {
		t.Fatalf("remote balance = %s, want 1", got)
	}
	if got := view.GetState(addr, key); got != value {
		t.Fatalf("remote storage = %x, want %x", got, value)
	}
	db.Finalise(params.Rules{IsEIP158: true})
	for range 2 {
		// Prepare replaces the access list each transaction. An existing view must
		// suspend the current list and restore it for subsequent execution reads.
		db.Prepare(params.Rules{IsAmsterdam: true}, common.Address{}, common.Address{}, nil, nil, nil)
		list := db.stateAccessList
		view.GetBalance(addr)
		view.GetState(addr, key)
		if len(list.Accounts) != 0 {
			t.Fatalf("tracer reads added %d accounts to block access list", len(list.Accounts))
		}
		if db.stateAccessList != list {
			t.Fatal("tracer did not restore the execution access list")
		}
		db.GetState(addr, key)
		account := list.Accounts[addr]
		if account == nil {
			t.Fatal("execution account read was not recorded")
		}
		if _, ok := account.StorageReads[key]; !ok {
			t.Fatal("execution storage read was not recorded")
		}
	}
}

func TestForkStateRollbackAfterFinalise(t *testing.T) {
	addr, key := common.Address{1}, common.Hash{1}
	db, err := NewForkedStateDb(types.EmptyRootHash, NewDatabaseForTesting(), &forkStorageProvider{value: common.Hash{2}})
	if err != nil {
		t.Fatal(err)
	}
	// Clear a remote slot in one transaction, then revert the next one.
	// Reverting must not forget the provider's dirty mark for the first write.
	db.Snapshot()
	db.SetState(addr, key, common.Hash{})
	db.Finalise(params.Rules{IsEIP158: true})
	db.RevertToSnapshot(db.Snapshot())
	if current, committed := db.GetStateAndCommittedState(addr, key); current != (common.Hash{}) || committed != (common.Hash{}) {
		t.Fatalf("reverted transaction resurrected remote storage: (%x, %x)", current, committed)
	}
}

func TestForkTracerColdRead(t *testing.T) {
	addr, key, value := common.Address{1}, common.Hash{1}, common.Hash{2}
	rules := params.Rules{IsAmsterdam: true, IsEIP158: true}
	for _, execute := range []bool{false, true} {
		db, err := NewForkedStateDb(types.EmptyRootHash, NewDatabaseForTesting(), &forkStorageProvider{value: value})
		if err != nil {
			t.Fatal(err)
		}
		db.Prepare(rules, common.Address{}, common.Address{}, nil, nil, nil)
		if got := NewTracerView(db).GetState(addr, key); got != value {
			t.Fatalf("cold tracer read = %x, want %x", got, value)
		}
		if !execute {
			if list := db.Finalise(rules); len(list.Accounts) != 0 {
				t.Errorf("tracer-only import persisted %d accounts", len(list.Accounts))
			}
			continue
		}
		// An execution read after a cold tracer read still counts as an access.
		if got := db.GetState(addr, key); got != value {
			t.Fatalf("execution read = %x, want %x", got, value)
		}
		account := db.stateAccessList.Accounts[addr]
		if account == nil {
			t.Fatal("missing execution account")
		}
		if _, ok := account.StorageReads[key]; !ok {
			t.Fatal("missing execution storage read after cold tracer read")
		}
	}
}
