package client

import (
	"strconv"
	"strings"
	"time"
)

// Time formats a time as a ClickHouse DateTime64(9) parameter.
func Time(at time.Time) string { return at.UTC().Format("2006-01-02 15:04:05.999999999") }

// AddTime appends a typed time comparison unless at is zero.
func AddTime(where []string, parameters map[string]string, column, name, comparison string, at time.Time) []string {
	if at.IsZero() {
		return where
	}
	parameters[name] = Time(at)
	return append(where, column+" "+comparison+" {"+name+":DateTime64(9, 'UTC')}")
}

func AddHourRange(where []string, parameters map[string]string, column string, from, to time.Time) []string {
	if !from.IsZero() {
		parameters["hour_from"] = Time(from.UTC().Truncate(time.Hour))
		where = append(where, "toStartOfHour("+column+") >= {hour_from:DateTime64(9, 'UTC')}")
	}
	if !to.IsZero() {
		parameters["hour_to"] = Time(to.UTC().Truncate(time.Hour))
		where = append(where, "toStartOfHour("+column+") <= {hour_to:DateTime64(9, 'UTC')}")
	}
	return where
}

// AddEquals appends a typed equality filter for each non-empty value.
func AddEquals(where []string, parameters map[string]string, filters ...[3]string) []string {
	for _, filter := range filters {
		column, name, value := filter[0], filter[1], filter[2]
		if value != "" {
			where = append(where, column+" = {"+name+":String}")
			parameters[name] = value
		}
	}
	return where
}

// InStrings binds values as one parameter each, for an IN list the skip indexes can use.
func InStrings(column, prefix string, values []string, parameters map[string]string) string {
	return inValues(column, prefix, values, parameters, "String")
}

func InUUIDs(column, prefix string, values []string, parameters map[string]string) string {
	return inValues(column, prefix, values, parameters, "UUID")
}

func inValues(column, prefix string, values []string, parameters map[string]string, kind string) string {
	names := make([]string, len(values))
	for index, value := range values {
		name := prefix + strconv.Itoa(index)
		parameters[name] = value
		names[index] = "{" + name + ":" + kind + "}"
	}
	return column + " IN (" + strings.Join(names, ", ") + ")"
}

// MaxTime is the later of two times.
func MaxTime(first, second time.Time) time.Time {
	if second.After(first) {
		return second
	}
	return first
}
