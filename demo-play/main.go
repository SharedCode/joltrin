//go:build js && wasm

// The WebAssembly side of Joltrin Gatekeeper. See demo-play/game.
package main

import (
	"encoding/json"
	"syscall/js"

	"github.com/sharedcode/joltrin/v5/demo-play/game"
	"github.com/sharedcode/joltrin/v5/verify"
)

var g *game.Game

type reply struct {
	Game  *game.Game     `json:"game,omitempty"`
	Out   []game.Outcome `json:"out,omitempty"`
	Stars int            `json:"stars"`
	Error string         `json:"error,omitempty"`
}

func answer(out []game.Outcome, err error) string {
	r := reply{Game: g, Out: out}
	if g != nil {
		r.Stars = g.Stars()
	}
	if err != nil {
		r.Error = err.Error()
	}
	b, _ := json.Marshal(r)
	return string(b)
}

func export(name string, f func(args []js.Value) string) {
	js.Global().Set(name, js.FuncOf(func(_ js.Value, args []js.Value) any { return f(args) }))
}

func main() {
	export("gatekeeperStart", func(a []js.Value) string {
		next, err := game.New(a[0].String(), a[1].String())
		if err != nil {
			return answer(nil, err)
		}
		g = next
		return answer([]game.Outcome{g.FirstAttempt()}, nil)
	})
	export("gatekeeperTurn", func(a []js.Value) string {
		ids := make([]verify.StepID, a[0].Length())
		for i := range ids {
			ids[i] = verify.StepID(a[0].Index(i).String())
		}
		return answer(g.Turn(ids))
	})
	export("gatekeeperConfirm", func(a []js.Value) string {
		return answer(nil, g.Confirm(verify.StepID(a[0].String())))
	})
	js.Global().Set("gatekeeperReady", true)
	select {}
}
