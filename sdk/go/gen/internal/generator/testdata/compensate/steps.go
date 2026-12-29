package compensate

type In struct {
	Value string `argyll:"compensated:true"`
}

type Out struct {
	ID string `argyll:"compensated:true"`
}

type UndoArgs struct{ ID string }

//argyll:step
//argyll:compensate Undo;timeout:2500
func Run(in In) (Out, error) { return Out{}, nil }

func Undo(UndoArgs) error { return nil }

//argyll:wrap
//argyll:compensate Unwrap
func Wrapped(value string) (result int) { return 0 }

func Unwrap(result int) {}

//argyll:step
//argyll:compensate Reset
func Empty() {}

func Reset() {}
