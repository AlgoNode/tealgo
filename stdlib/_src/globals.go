// Derived from AVM.sol, Copyright (C) 2026 Algorand Foundation.
// License: MIT, see ../LICENSE.
// Source: github.com/algorandfoundation/puya-sol/src/libs/AVM.sol
// at 8285292d4197c786ec7d5c4c5635bb8f69b29cbc.
// Translated to TealGo for the ARC-4 profile, 2026-12-27.

//tealgo:package
package globals

func CurrentApplicationID() uint64       { return app.ID }
func CurrentApplicationAddress() address { return app.Address }
func CreatorAddress() address            { return app.Creator }
func GroupID() bytes                     { return global.GroupID }
func LatestTimestamp() uint64            { return global.LatestTimestamp }
func Round() uint64                      { return global.Round }
func OpcodeBudget() uint64               { return global.OpcodeBudget }
func CallerApplicationID() uint64        { return app.CallerID }
