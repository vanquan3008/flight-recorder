package pgvalue

import (
	"math"
	"testing"
	"time"
)

func TestOptionalValuesBecomeNull(t *testing.T) {
	if OrNil("") != nil || OrNil(0) != nil || *OrNil("checkout") != "checkout" {
		t.Fatal("OrNil must map only the zero value to NULL")
	}
	if TimeOrNil(time.Time{}) != nil || TimeOrNil(time.Unix(1, 0)) == nil {
		t.Fatal("TimeOrNil must map only the zero time to NULL")
	}
	if NanosOrNil(0) != nil || *NanosOrNil(time.Millisecond) != 1_000_000 {
		t.Fatal("NanosOrNil must store nanoseconds")
	}
}

func TestNumericConversionsStayInRange(t *testing.T) {
	status := int32(503)
	if IntPointer(nil) != nil || *IntPointer(&status) != 503 {
		t.Fatal("IntPointer must widen without losing NULL")
	}
}

func TestStringOrEmptyReadsNullAsEmpty(t *testing.T) {
	value := "checkout"
	if StringOrEmpty(nil) != "" || StringOrEmpty(&value) != "checkout" {
		t.Fatal("StringOrEmpty must map only NULL to the empty string")
	}
}

func TestPageLimitBounds(t *testing.T) {
	cases := []struct {
		name  string
		limit int
		want  int32
	}{
		{name: "negative", limit: -10, want: 1},
		{name: "zero", limit: 0, want: 1},
		{name: "positive", limit: 25, want: 26},
		{name: "near max", limit: math.MaxInt32 - 1, want: math.MaxInt32},
		{name: "at max", limit: math.MaxInt32, want: math.MaxInt32},
		{name: "overflow int32", limit: math.MaxInt, want: math.MaxInt32},
	}
	for _, tc := range cases {
		if got := PageLimit(tc.limit); got != tc.want {
			t.Fatalf("%s: PageLimit(%d) = %d, want %d", tc.name, tc.limit, got, tc.want)
		}
	}
}
