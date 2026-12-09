package deploy

import "errors"

type Step int

const (
	StepNone Step = iota
	StepStart
	StepSmoke
	StepGate
	StepOther
	StepReady
)

var stepNames = map[Step]string{
	StepNone: "none", StepStart: "start", StepSmoke: "smoke", StepGate: "gate", StepOther: "other", StepReady: "ready",
}

func (s Step) String() string {
	return stepNames[s]
}

type StepError struct {
	Step Step
	Err  error
}

func (e *StepError) Error() string {
	return e.Err.Error()
}

func (e *StepError) Unwrap() error {
	return e.Err
}

func inStep(step Step, err error) error {
	if err == nil {
		return nil
	}
	var known *StepError
	if errors.As(err, &known) && known.Step == step {
		return err
	}
	return &StepError{Step: step, Err: err}
}

func StepOf(err error) Step {
	if err == nil {
		return StepNone
	}
	var stepped *StepError
	if errors.As(err, &stepped) {
		return stepped.Step
	}
	return StepOther
}
