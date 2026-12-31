package golden_test

func (s *scenario) crowdfunding() {
	s.deploy(uint64(80_000), uint64(12))
	s.reject(s.bob.Pledge(18_900), "cover box minimum")
	s.want(s.bob.Pledge(58_900), uint64(40_000))
	s.want(s.bob.Pledge(10_000), uint64(50_000))
	s.reject(s.owner.Collect(), "goal or payout")
	s.want(s.carol.Pledge(48_900), uint64(80_000))
	s.want(s.owner.Collect(), uint64(80_000))
	s.reject(s.owner.Collect(), "goal or payout")
	s.want(s.carol.Refund(), uint64(18_900))
	s.want(s.bob.Refund(), uint64(18_900))
	s.state("raised", 80_000)
	app := s.deploy(uint64(80_000), uint64(4))
	before := s.balance(app.Address())
	s.want(s.bob.Pledge(58_900), uint64(40_000))
	s.reject(s.bob.Refund(), "no refund")
	s.advance(4)
	s.want(s.bob.Refund(), uint64(58_900))
	s.reject(s.bob.Refund(), "no pledge")
	if s.balance(app.Address()) != before {
		s.Fatal("refund imbalance")
	}
}

func (s *scenario) vesting() {
	id := s.coin(1000, s.b)
	s.deploy(s.b.Address, uint64(4))
	s.want(s.owner.OpenAsset(id), nil)
	start := s.want(s.owner.Fund(id, 1000), uint64(1000)).TransactionInfo.ConfirmedRound
	first := s.send(s.bob.Claim(id))
	elapsed := first.TransactionInfo.ConfirmedRound - start
	if elapsed == 0 || elapsed >= 4 || first.ReturnValue != 250*elapsed {
		s.Fatalf("grant after %d rounds: %v", elapsed, first.ReturnValue)
	}
	s.reject(s.carol.Claim(id), "only beneficiary")
	s.advance(4)
	s.want(s.bob.Claim(id), uint64(1000)-250*elapsed)
	s.reject(s.bob.Claim(id), "nothing vested")
	if s.units(s.b.Address, id) != 1000 {
		s.Fatal("grant missing")
	}
}

func (s *scenario) escrow() {
	s.deploy(s.b.Address)
	before := s.balance(s.b.Address)
	s.want(s.owner.LockEscrow(40_000), uint64(40_000))
	s.reject(s.carol.Settle(s.b.Address), "not a party")
	s.want(s.owner.Settle(s.b.Address), uint64(40_000))
	if s.balance(s.b.Address) != before+40_000 {
		s.Fatal("seller unpaid")
	}
	s.reject(s.owner.Settle(s.b.Address), "empty escrow")
	s.want(s.owner.LockEscrow(10_000), uint64(10_000))
	s.want(s.bob.Settle(s.a.Address), uint64(10_000))
	s.state("held", 0)
}

func (s *scenario) marketplace() {
	id := s.coin(1, s.b)
	s.deploy(id, uint64(100_000))
	item := s.owner.Transfer(s.b.Address, id, 1)
	before := s.balance(s.a.Address)
	s.reject(s.bob.Buy(99_999, item), "wrong payment")
	if s.units(s.b.Address, id) != 0 || s.balance(s.a.Address) != before {
		s.Fatal("refusal did not roll back")
	}
	s.want(s.bob.Buy(100_000, item), id)
	if s.units(s.b.Address, id) != 1 || s.balance(s.a.Address) != before+99_000 {
		s.Fatal("incorrect settlement")
	}
}

func (s *scenario) multisig() {
	to := s.node.Account(s, 1_000_000).Address
	s.deploy(s.b.Address, s.c.Address, to, uint64(60_000))
	s.want(s.owner.Approve(to), false)
	s.reject(s.owner.Approve(to), "closed or duplicate")
	if s.balance(to) != 1_000_000 {
		s.Fatal("paid before quorum")
	}
	s.want(s.carol.Approve(to), true)
	s.reject(s.bob.Approve(to), "closed or duplicate")
	if s.balance(to) != 1_060_000 {
		s.Fatal("wrong payout")
	}
}

func (s *scenario) timelock() {
	s.deploy(s.b.Address)
	lock := s.send(s.owner.LockUntil(25_000, 4))
	if lock.ReturnValue != lock.TransactionInfo.ConfirmedRound+4 {
		s.Fatal("wrong deadline")
	}
	s.reject(s.bob.Release(), "locked")
	s.advance(4)
	s.want(s.bob.Release(), uint64(25_000))
	s.reject(s.bob.Release(), "locked")
}
