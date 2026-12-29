package stepshapes

import "errors"

type In struct {
	Required string  `argyll:";mapping:source"`
	Optional *string `argyll:";collect:all;for_each:true;mapping:fallback"`
}

type Out struct {
	Result string `argyll:";mapping:result"`
}

//argyll:step
func Empty() {}

//argyll:step
func EmptyError() error { return errors.New("bad") }

//argyll:step
func Source() Out { return Out{} }

//argyll:step
func SourceError() (Out, error) { return Out{}, nil }

//argyll:step
func NoResult(in In) {}

//argyll:step
func ErrorOnly(in In) error { return errors.New("bad") }

//argyll:step
func ResultOnly(in In) Out { return Out{} }

//argyll:step
func ResultError(in In) (Out, error) { return Out{}, nil }
