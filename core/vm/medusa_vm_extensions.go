package vm

import (
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/tracing"
)

// MEDUSA: This entire file defines extensions for this package, used to power medusa features.

// ConfigExtensions defines extended properties to be inherited by the Config.
// Note: Ensure any values which are added here and were not set do not change default EVM behaviour.
type ConfigExtensions struct {
	// CallCallerOverride selects the caller and value payer before CALL starts.
	// If unset, every frame uses the original caller.
	CallCallerOverride CallCallerOverrideFunc

	// OverrideCodeSizeCheck indicates whether code size checks should be disabled.
	OverrideCodeSizeCheck bool

	// AdditionalPrecompiles defines additional precompile contracts to be used by the VM.
	AdditionalPrecompiles map[common.Address]PrecompiledContract

	// ContractAddressOverrides maps the hash of a contract's init bytecode to the hardcoded address to where it should be
	// deployed. This allows for deterministic deployments of contracts.
	ContractAddressOverrides map[common.Hash]common.Address
}

// CallCallerOverrideContext identifies a CALL before its caller is used for
// tracing, balance checks, value transfer, and child-frame construction.
type CallCallerOverrideContext struct {
	Depth int
	From  common.Address
	To    common.Address
}

// CallCallerOverrideFunc can replace the caller used by a CALL. The returned
// address becomes both the child frame's caller and the source of any value
// transfer.
type CallCallerOverrideFunc func(CallCallerOverrideContext) common.Address

// codeSizeCheckDisabled keeps a nil extension equivalent to upstream defaults.
func (c Config) codeSizeCheckDisabled() bool {
	return c.ConfigExtensions != nil && c.OverrideCodeSizeCheck
}

// ContractFromScope returns the executing contract behind a Geth opcode hook,
// or nil for a foreign context. Medusa uses the live frame for caller overrides
// and its code hash for coverage. The contract belongs to the current call.
func ContractFromScope(scope tracing.OpContext) *Contract {
	ctx, ok := scope.(*opcodeContext)
	if !ok || ctx == nil || ctx.ScopeContext == nil {
		return nil
	}
	return ctx.Contract
}
