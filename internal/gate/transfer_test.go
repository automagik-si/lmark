package gate

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTransferMeasuresRedirectsAndOpenLegsOnce(t *testing.T) {
	t.Parallel()
	l := newTransferLedger()
	l.started = time.Now()
	event := func(session, suffix, params string) {
		l.event(cdpMessage{Method: "Network." + suffix, Session: session, Params: json.RawMessage(params)})
	}
	event("page", "requestWillBeSent", `{"requestId":"1","timestamp":99,"request":{"url":"http://local/"}}`)
	event("page", "requestWillBeSent", `{"requestId":"1","timestamp":99.1,"request":{"url":"http://local/index"},"redirectResponse":{"encodedDataLength":75}}`)
	event("page", "responseReceived", `{"requestId":"1","timestamp":99.2,"response":{"url":"http://local/index","encodedDataLength":50}}`)
	event("page", "loadingFinished", `{"requestId":"1","timestamp":99.3,"encodedDataLength":300}`)
	event("worker", "requestWillBeSent", `{"requestId":"1","timestamp":101,"request":{"url":"http://local/stream"}}`)
	event("worker", "responseReceived", `{"requestId":"1","timestamp":101.1,"response":{"url":"http://local/stream","encodedDataLength":120}}`)
	event("worker", "dataReceived", `{"requestId":"1","timestamp":105,"encodedDataLength":50}`)
	event("worker", "loadingFinished", `{"requestId":"1","timestamp":105.01,"encodedDataLength":1000}`)
	event("page", "responseReceived", `{"requestId":"2","timestamp":102,"response":{"url":"data:,","encodedDataLength":-1}}`)
	event("page", "loadingFinished", `{"requestId":"2","timestamp":102.01,"encodedDataLength":0}`)
	load := transferEvent{timestamp: 100, at: time.Now()}
	bytes, legs, open, gaps := l.total(load)
	if bytes != 545 || legs != 3 || open != 1 || len(gaps) != 0 {
		t.Fatalf("unexpected ledger: bytes=%d legs=%d open=%d gaps=%v", bytes, legs, open, gaps)
	}
	event("page", "loadingFinished", `{"requestId":"lost","timestamp":103,"encodedDataLength":300}`)
	if _, _, _, gaps := l.total(load); len(gaps) == 0 {
		t.Fatal("an orphaned network completion must invalidate the ledger")
	}
}

func TestTransferCountsWorkerScriptsAcrossTargetAttachment(t *testing.T) {
	t.Parallel()
	l := newTransferLedger()
	l.started = time.Now()
	event := func(session, method, params string) {
		l.event(cdpMessage{Method: method, Session: session, Params: json.RawMessage(params)})
	}
	event("", "Target.attachedToTarget", `{"sessionId":"worker","targetInfo":{"type":"worker","url":"http://local/worker.js"}}`)
	event("", "Target.attachedToTarget", `{"sessionId":"service","targetInfo":{"type":"service_worker","url":"http://local/service.js"}}`)
	event("page", "Network.requestWillBeSent", `{"requestId":"script","timestamp":99,"request":{"url":"http://local/worker.js"}}`)
	event("worker", "Network.responseReceived", `{"requestId":"script","type":"Script","timestamp":101,"response":{"url":"http://local/worker.js","encodedDataLength":40}}`)
	event("worker", "Network.loadingFinished", `{"requestId":"script","timestamp":102,"encodedDataLength":200}`)
	event("service", "Network.responseReceived", `{"requestId":"sw","type":"Script","timestamp":103,"response":{"url":"http://local/service.js","encodedDataLength":40}}`)
	event("service", "Network.loadingFinished", `{"requestId":"sw","timestamp":104,"encodedDataLength":170}`)
	bytes, legs, open, gaps := l.total(transferEvent{timestamp: 100, at: time.Now()})
	if bytes != 370 || legs != 2 || open != 0 || len(gaps) != 0 {
		t.Fatalf("unexpected ledger: bytes=%d legs=%d open=%d gaps=%v", bytes, legs, open, gaps)
	}
}
