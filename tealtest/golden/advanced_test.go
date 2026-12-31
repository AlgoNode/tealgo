package golden_test

import (
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/AlgoNode/tealgo/tealtest/golden"
)

func (s *scenario) amm() {
	id := s.coin(200_000, s.b)
	app := s.deploy(id)
	s.want(s.owner.OpenPool(id), nil)
	s.want(s.owner.Seed(id, 1_000_000, 100_000), uint64(100_000))
	before := s.balance(app.Address())
	s.reject(s.bob.Swap(id, 100_000, 9091), "slippage")
	if s.balance(app.Address()) != before {
		s.Fatal("retained failed swap")
	}
	s.want(s.bob.Swap(id, 100_000, 9090), uint64(9090))
	s.state("cash", 1_100_000)
	s.state("units", 90_910)
	if s.units(s.b.Address, id) != 9090 {
		s.Fatal("wrong output")
	}
	s.want(s.owner.Drain(id), nil)
	if s.units(app.Address(), id) != 0 {
		s.Fatal("pool not drained")
	}
}

func (s *scenario) staking() {
	app := s.deploy(uint64(4))
	s.want(s.owner.Sponsor(2_000), uint64(2_000))
	before := s.balance(app.Address())
	s.want(s.bob.Stake(100_000), uint64(101_000))
	s.reject(s.bob.Exit(), "stake locked")
	s.reject(s.carol.Stake(200_000), "bonus unavailable")
	s.advance(4)
	s.want(s.bob.Exit(), uint64(101_000))
	s.reject(s.bob.Exit(), "stake locked")
	s.state("rewards", 1000)
	if s.balance(app.Address()) != before-1000 {
		s.Fatal("reward imbalance")
	}
}

// outsider is somebody who has no part in the application.
func (s *scenario) outsider() golden.Client {
	return golden.Client{App: s.owner.App, From: s.node.Account(s, 1_000_000)}
}

func (s *scenario) governance() {
	s.deploy(s.b.Address, s.c.Address)
	s.want(s.owner.Propose(99, 10), uint64(1))
	s.want(s.owner.Ballot(1, true), uint64(2))
	s.reject(s.owner.Ballot(1, true), "already voted")
	s.reject(s.outsider().Ballot(1, true), "not a member")
	s.want(s.bob.Current(), uint64(0))
	s.want(s.carol.Ballot(1, true), uint64(3))
	s.want(s.bob.Current(), uint64(99))
	s.want(s.owner.Propose(500, 3), uint64(2))
	s.reject(s.bob.Ballot(1, true), "wrong proposal")
	s.advance(3)
	s.reject(s.carol.Ballot(2, true), "wrong proposal")
	s.state("limit", 99)
}

func (s *scenario) oracle() {
	s.deploy(s.b.Address, s.c.Address)
	s.want(s.bob.Report(1, 105), uint64(0))
	s.reject(s.bob.Report(1, 111), "duplicate observation")
	s.reject(s.outsider().Report(1, 111), "unknown reporter")
	s.want(s.carol.Report(1, 5000), uint64(0))
	s.reject(s.owner.Read(5), "stale price")
	s.want(s.owner.Report(1, 100), uint64(105))
	s.want(s.owner.Read(5), uint64(105))
	s.reject(s.owner.Report(1, 100), "bad observation")
	s.advance(3)
	s.reject(s.owner.Read(1), "stale price")
	s.state("epoch", 2)
}

func (s *scenario) factory() {
	s.deploy()
	s.reject(s.carol.Spawn(3), "only factory owner")
	id := s.send(s.owner.Spawn(3)).ReturnValue.(uint64)
	s.state("last", id)
	s.want(s.bob.Next(id, 3), uint64(4))
	child := s.node.Attach(tealtest.Build(s, sources+"beginner/counter.go", nil), id)
	if child.Global(s, "count") != uint64(4) {
		s.Fatal("child did not change")
	}
}

func (s *scenario) arbitrage() {
	id := s.coin(50, s.b, s.c)
	s.deploy()
	cost := s.bob.Payment(s.a.Address, 100_000)
	buy := s.owner.Transfer(s.b.Address, id, 10)
	sell := s.bob.Transfer(s.c.Address, id, 10)
	proceeds := s.carol.Payment(s.b.Address, 110_000)
	before := s.balance(s.b.Address)
	s.reject(s.bob.Trade(cost, buy, sell, proceeds, 7001), "insufficient profit")
	if s.balance(s.b.Address) != before || s.units(s.a.Address, id) != 50 {
		s.Fatal("failed trade changed balances")
	}
	s.want(s.bob.Trade(cost, buy, sell, proceeds, 7000), uint64(7000))
	if s.balance(s.b.Address) != before+7000 || s.units(s.b.Address, id) != 0 || s.units(s.c.Address, id) != 10 {
		s.Fatal("trade did not settle")
	}
}
