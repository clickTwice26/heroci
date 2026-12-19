package actions

import (
	"context"
	"fmt"
)

func (inv *invocation) node(context.Context) (Result, error) {
	return Result{}, fmt.Errorf("%s: node actions are not supported yet", inv.ref)
}

func (inv *invocation) docker(context.Context) (Result, error) {
	return Result{}, fmt.Errorf("%s: docker actions are not supported yet", inv.ref)
}
