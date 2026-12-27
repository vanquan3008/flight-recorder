package openapi

import "reflect"

// Route describes an API operation rendered into the OpenAPI specification.
type Route struct {
	Path          string
	Method        string
	Scope         string
	Tags          []string
	OperationID   string
	SuccessStatus int
	RequestBody   bool
	Public        bool
	Summary       string
	Description   string
	Query         []string
	Headers       []string
	Request       reflect.Type
	Response      Body
}

// BodyKind selects how a success body is wrapped on the wire.
type BodyKind int

const (
	BodyUntyped BodyKind = iota
	BodyObject
	BodyPage // {"data": [T], "next_cursor": "..."}
	BodyList // {"data": [T]}
	BodyEmpty
	BodyEventStream
	BodyFile // NDJSON or CSV
)

type Body struct {
	Kind BodyKind
	Type reflect.Type
}

func Object[T any]() Body { return Body{Kind: BodyObject, Type: reflect.TypeFor[T]()} }
func Page[T any]() Body   { return Body{Kind: BodyPage, Type: reflect.TypeFor[T]()} }
func List[T any]() Body   { return Body{Kind: BodyList, Type: reflect.TypeFor[T]()} }
func Empty() Body         { return Body{Kind: BodyEmpty} }

// File is a download in the format the request chose.
func File() Body                  { return Body{Kind: BodyFile} }
func EventStream() Body           { return Body{Kind: BodyEventStream} }
func TypeOf[T any]() reflect.Type { return reflect.TypeFor[T]() }
