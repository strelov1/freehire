package atsapply

import "github.com/strelov1/freehire/internal/ingest/applyform"

func yesNo() []applyform.Option {
	return []applyform.Option{{Label: "Yes", Value: "1"}, {Label: "No", Value: "0"}}
}

func yesNoField(label string) MergedField {
	return MergedField{ID: "question_1", Label: label, Kind: "select", Required: true, Options: yesNo()}
}
