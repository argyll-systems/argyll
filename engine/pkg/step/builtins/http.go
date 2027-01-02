package builtins

import (
	"context"
	"errors"
	"fmt"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/step"
)

var (
	ErrNoCallbackURL    = errors.New("callback URL required")
	ErrNoCallbackSecret = errors.New("callback secret required")
)

// HTTP returns the standard HTTP-backed Step handler
func HTTP(client Client, callback CallbackURL) *step.Handler {
	return &step.Handler{
		Validate:   validateHTTP(callback),
		Resource:   httpResource(client),
		Invoke:     invokeHTTP(client, callback),
		Compensate: compensateHTTP(client, callback),
	}
}

func httpResource(client Client) step.ResourceFunc {
	return func(st *api.Step) (step.Resource, error) {
		url := st.HTTP.Health
		if url == "" {
			return step.HashResource(st)
		}
		return step.Resource{
			ID: step.ResourceID(url),
			Check: func(ctx context.Context) api.HealthState {
				return client.CheckHealth(ctx, url)
			},
		}, nil
	}
}

// validateHTTP refuses async work whose outcome the host cannot hear about, which would otherwise
// register a Step that never settles
func validateHTTP(callback CallbackURL) step.ValidateFunc {
	return func(st *api.Step) error {
		if callback != nil {
			return nil
		}
		if st.HTTP.Invoke.Async() || st.HTTP.Compensate.Async() {
			return fmt.Errorf("%w: %s", ErrNoCallbackURL, st.ID)
		}
		return nil
	}
}

func compensateHTTP(client Client, callback CallbackURL) step.WorkFunc {
	return func(
		rt step.Runtime, st *api.Step, args api.Args, token api.Token,
	) error {
		async := st.HTTP.Compensate.Async()
		meta := metadata(rt, token)
		if async && callback != nil {
			url, err := callbackURL(rt, callback, token, api.ActionCompensate)
			if err != nil {
				return err
			}
			meta[api.MetaWebhookURL] = url
		}
		if err := client.Compensate(st, args, meta); err != nil {
			return err
		}
		if async {
			return nil
		}
		return rt.CompleteWork(token, nil)
	}
}

func invokeHTTP(client Client, callback CallbackURL) step.WorkFunc {
	return func(
		rt step.Runtime, st *api.Step, inputs api.Args, token api.Token,
	) error {
		async := st.HTTP.Invoke.Async()
		meta := metadata(rt, token)
		if async && callback != nil {
			url, err := callbackURL(rt, callback, token, api.ActionInvoke)
			if err != nil {
				return err
			}
			meta[api.MetaWebhookURL] = url
		}
		outputs, err := client.Invoke(st, inputs.Apply(st.MetaInputs(meta)), meta)
		if err != nil {
			return err
		}
		if async {
			return nil
		}
		return rt.CompleteWork(token, outputs)
	}
}

func callbackURL(
	rt step.Runtime, callback CallbackURL, tkn api.Token, action api.CallbackAction,
) (string, error) {
	c, ok := rt.(interface{ CallbackSecret(api.Token) string })
	if !ok {
		return "", ErrNoCallbackSecret
	}
	secret := c.CallbackSecret(tkn)
	if secret == "" {
		return "", ErrNoCallbackSecret
	}
	fs := api.FlowStep{
		FlowID: rt.FlowID(),
		StepID: rt.StepID(),
	}
	return callback(fs, tkn, action, secret), nil
}

func metadata(rt step.Runtime, token api.Token) api.Metadata {
	fs := api.FlowStep{
		FlowID: rt.FlowID(),
		StepID: rt.StepID(),
	}
	return rt.Metadata().ForWork(fs, token)
}
