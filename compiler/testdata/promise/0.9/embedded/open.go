// Package open accepts every call with any arguments.
//
//tealgo:app global=1,1
package open

//tealgo:router
//tealgo:wire create NoOp bare
//tealgo:wire call NoOp,OptIn,CloseOut,UpdateApplication,DeleteApplication bare
func Route() bool { return true }

//tealgo:clear
func Clear() bool { return true }
