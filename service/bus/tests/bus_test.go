package tests

import (
	"context"
	"testing"
	"time"

	"looz.ws/typstify/service/bus"
)

func TestEmit(t *testing.T) {
	ctx, cancel := context.WithDeadline(context.Background(), <-time.After(time.Second*3))
	defer cancel()

	eb := bus.NewEventBus(ctx, false)

	var tag int
	eb.Subscribe(&tag, "testclient", "anytopic|anothertopic", func(topic string, data interface{}) {
		t.Log("executing client callback", topic, data)
	})

	eb.Emit("anytopic", "anydata")
	eb.Emit("anothertopic", "anydata2")

	// time.Sleep(time.Second * 5)
}
