package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

// writeLog records every write in order, per signal, and can fail one kind of write.
type writeLog struct {
	mu      sync.Mutex
	calls   []string
	failing string
}

func (log *writeLog) record(call string, events []telemetry.Event) error {
	log.mu.Lock()
	defer log.mu.Unlock()
	for _, event := range events {
		call += " " + event.ID
	}
	log.calls = append(log.calls, call)
	if log.failing != "" && strings.HasPrefix(call, log.failing) {
		return errors.New(log.failing + " failed")
	}
	return nil
}

func (log *writeLog) StoreLogs(_ context.Context, _, _ string, events []telemetry.Event) error {
	return log.record("logs", events)
}

func (log *writeLog) StoreSpans(_ context.Context, _, _ string, events []telemetry.Event) error {
	return log.record("spans", events)
}

func (log *writeLog) StoreFailures(_ context.Context, _, _ string, events []telemetry.Event) error {
	return log.record("failures", events)
}

func (log *writeLog) RecordFailures(_ context.Context, _ config.IngestionConfig, events []telemetry.Event) error {
	return log.record("incidents", events)
}

func writerBatch() []telemetry.Event {
	return []telemetry.Event{
		{ID: "info", Signal: telemetry.SignalLog, SeverityNumber: 9},
		{ID: "error-log", Signal: telemetry.SignalLog, SeverityNumber: 17},
		{ID: "ok-span", Signal: telemetry.SignalTrace, Status: "OK"},
		{ID: "error-span", Signal: telemetry.SignalTrace, Status: "ERROR"},
	}
}

func TestEventWriterStoresFailuresBeforeLinkingThem(t *testing.T) {
	log := &writeLog{}
	writer := eventWriter{telemetry: log, incidents: log}
	if err := writer.StoreEvents(context.Background(), config.IngestionConfig{}, writerBatch()); err != nil {
		t.Fatal(err)
	}
	// Logs and spans run concurrently; each signal's failures follow its own write.
	at := func(call string) int { return slices.Index(log.calls, call) }
	if at("logs info error-log") > at("failures error-log") || at("spans ok-span error-span") > at("failures error-span") {
		t.Fatalf("a failure was stored before its signal: %v", log.calls)
	}
	if len(log.calls) != 5 || log.calls[4] != "incidents error-log error-span" {
		t.Fatalf("calls = %v; PostgreSQL must link only the failures, after every ClickHouse write", log.calls)
	}
}

func TestEventWriterLinksNothingWhenClickHouseFails(t *testing.T) {
	log := &writeLog{failing: "failures"}
	writer := eventWriter{telemetry: log, incidents: log}
	if err := writer.StoreEvents(context.Background(), config.IngestionConfig{}, writerBatch()); err == nil {
		t.Fatal("a failed ClickHouse write was acknowledged")
	}
	for _, call := range log.calls {
		if strings.HasPrefix(call, "incidents") {
			t.Fatalf("PostgreSQL linked events ClickHouse did not store: %v", log.calls)
		}
	}
}

func TestEventWriterSkipsFailureWritesForAHealthyBatch(t *testing.T) {
	log := &writeLog{}
	writer := eventWriter{telemetry: log, incidents: log}
	healthy := writerBatch()[:1]
	if err := writer.StoreEvents(context.Background(), config.IngestionConfig{}, healthy); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(log.calls, []string{"logs info"}) {
		t.Fatalf("calls = %v, want only the log write", log.calls)
	}
}

func TestEventWriterSharesSignalSlotsAcrossScopes(t *testing.T) {
	log := &writeLog{}
	writer := eventWriter{telemetry: log, incidents: log, writeSlots: make(chan struct{}, 2)}
	writer.writeSlots <- struct{}{}
	writer.writeSlots <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := writer.StoreEvents(ctx, config.IngestionConfig{}, writerBatch()); !errors.Is(err, context.Canceled) || len(log.calls) != 0 {
		t.Fatalf("exhausted slots: calls=%v, error=%v", log.calls, err)
	}
	<-writer.writeSlots
	if err := writer.StoreEvents(context.Background(), config.IngestionConfig{}, writerBatch()); err != nil || len(writer.writeSlots) != 1 {
		t.Fatalf("available slot: used=%d, error=%v", len(writer.writeSlots), err)
	}
}
