package vm

import (
	"bytes"
	"errors"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
)

func TestMedusaInitCodeSizeOverride(t *testing.T) {
	for _, test := range []struct {
		name  string
		gas   gasFunc
		rules params.Rules
		limit uint64
	}{
		{"CREATE Shanghai", gasCreateEip3860, params.Rules{IsShanghai: true}, params.MaxInitCodeSize},
		{"CREATE2 Shanghai", gasCreate2Eip3860, params.Rules{IsShanghai: true}, params.MaxInitCodeSize},
		{"CREATE Amsterdam", gasCreateEip8037, params.Rules{IsAmsterdam: true}, params.MaxInitCodeSizeAmsterdam},
		{"CREATE2 Amsterdam", gasCreate2Eip8037, params.Rules{IsAmsterdam: true}, params.MaxInitCodeSizeAmsterdam},
	} {
		t.Run(test.name, func(t *testing.T) {
			stack := newStackForTesting()
			stack.push(uint256.NewInt(test.limit + 1))
			stack.push(new(uint256.Int))
			stack.push(new(uint256.Int))
			evm := &EVM{chainRules: test.rules}
			if _, err := test.gas(evm, nil, stack, NewMemory(), 0); !errors.Is(err, ErrMaxInitCodeSizeExceeded) {
				t.Fatalf("default limit error = %v", err)
			}
			evm.Config.ConfigExtensions = &ConfigExtensions{OverrideCodeSizeCheck: true}
			if _, err := test.gas(evm, nil, stack, NewMemory(), 0); err != nil {
				t.Fatalf("override rejected: %v", err)
			}
		})
	}
}

func TestMedusaRuntimeCodeSizeOverride(t *testing.T) {
	for _, amsterdam := range []bool{false, true} {
		for _, override := range []bool{false, true} {
			db, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
			base := amsterdam8037EVM(db)
			cfg := *params.MergedTestChainConfig
			size := params.MaxCodeSize + 1
			if amsterdam {
				cfg.AmsterdamTime = new(uint64)
				size = params.MaxCodeSizeAmsterdam + 1
			}
			config := Config{}
			if override {
				config.ConfigExtensions = &ConfigExtensions{OverrideCodeSizeCheck: true}
			}
			evm := NewEVM(base.Context, db, &cfg, config)
			code := []byte{byte(PUSH3), byte(size >> 16), byte(size >> 8), byte(size), byte(PUSH0), byte(RETURN)}
			ret, _, _, err := evm.Create(common.Address{1}, code, NewGasBudget(1_000_000_000, 1_000_000_000), new(uint256.Int))
			if override {
				if err != nil || len(ret) != size {
					t.Fatalf("amsterdam=%v override failed: len=%d err=%v", amsterdam, len(ret), err)
				}
			} else if !errors.Is(err, ErrMaxCodeSizeExceeded) {
				t.Fatalf("amsterdam=%v default limit error = %v", amsterdam, err)
			}
		}
	}
}

type medusaTestPrecompile struct{}

func (medusaTestPrecompile) RequiredGas([]byte) uint64 { return 1 }
func (medusaTestPrecompile) Run(input []byte) ([]byte, error) {
	return append([]byte("custom:"), input...), nil
}
func (medusaTestPrecompile) Name() string { return "medusa-test" }

func TestMedusaPrecompileAndAddressOverrides(t *testing.T) {
	db, _ := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	evm := amsterdam8037EVM(db)
	precompileAddr, deployAddr := common.Address{1}, common.Address{2}
	code := []byte{byte(STOP)}
	evm.Config.ConfigExtensions = &ConfigExtensions{
		AdditionalPrecompiles:    map[common.Address]PrecompiledContract{precompileAddr: medusaTestPrecompile{}},
		ContractAddressOverrides: map[common.Hash]common.Address{crypto.Keccak256Hash(code): deployAddr},
	}
	ret, _, err := evm.Call(common.Address{}, precompileAddr, []byte("input"), NewGasBudget(1_000_000, 1_000_000), new(uint256.Int))
	if err != nil || !bytes.Equal(ret, []byte("custom:input")) {
		t.Fatalf("precompile result %q err=%v", ret, err)
	}
	_, addr, _, err := evm.Create(common.Address{}, code, NewGasBudget(1_000_000, 1_000_000), new(uint256.Int))
	if err != nil || addr != deployAddr {
		t.Fatalf("override deployment addr=%s err=%v", addr, err)
	}
	_, addr, _, err = evm.Create(common.Address{}, code, NewGasBudget(1_000_000, 1_000_000), new(uint256.Int))
	if err != nil || addr == deployAddr {
		t.Fatalf("override should be consumed: addr=%s err=%v", addr, err)
	}
}

func TestMedusaContractFromScope(t *testing.T) {
	db, err := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	if err != nil {
		t.Fatal(err)
	}
	caller, target, prank := common.Address{1}, common.Address{2}, common.Address{3}
	// Return CALLER as a full word so the result reflects the live frame.
	code := []byte{byte(CALLER), byte(PUSH0), byte(MSTORE), byte(PUSH1), 32, byte(PUSH0), byte(RETURN)}
	db.SetCode(target, code, tracing.CodeChangeUnspecified)
	evm := amsterdam8037EVM(db)
	defer evm.Release()
	evm.Config.Tracer = &tracing.Hooks{
		OnOpcode: func(_ uint64, op byte, _, _ uint64, scope tracing.OpContext, _ []byte, _ int, _ error) {
			if OpCode(op) != CALLER {
				return
			}
			if ContractFromScope(struct{ tracing.OpContext }{scope}) != nil {
				t.Fatal("foreign tracing context exposed a contract")
			}
			contract := ContractFromScope(scope)
			if contract == nil || contract.Address() != target || contract.Caller() != caller {
				t.Fatal("opcode context did not resolve the executing contract")
			}
			if want := crypto.Keccak256Hash(code); contract.CodeHash != want {
				t.Fatalf("executing code hash = %x, want %x", contract.CodeHash, want)
			}
			contract.SetCaller(prank)
		},
	}
	ret, _, err := evm.Call(caller, target, nil, NewGasBudget(100_000, 100_000), new(uint256.Int))
	if want := common.LeftPadBytes(prank.Bytes(), 32); err != nil || !bytes.Equal(ret, want) {
		t.Fatalf("CALLER returned %x, err=%v, want %x", ret, err, want)
	}
}
