package stepcontext

import argyll "github.com/argyll-systems/argyll/sdk/go"

type Ctx = argyll.StepContext

type Args struct {
	Order string `argyll:"compensated:true"`
}

//argyll:step
//argyll:compensate Undo
func Run(ctx Ctx, in Args) {}

func Undo(ctx Ctx, in Args) error { return nil }

//argyll:wrap (order-id) -> (reservation)
//argyll:compensate Release
func Reserve(ctx argyll.StepContext, id string) string { return id }

func Release(ctx argyll.StepContext, reservation string) {}

//argyll:wrap
func Audit(ctx argyll.StepContext) {}
