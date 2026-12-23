package main

import (
	"slices"
	"testing"
)

func TestQueueKeepsTheOrder(t *testing.T) {
	q := newQueue()
	var got []int
	q.add(func() {
		got = append(got, 1)
		q.add(func() { got = append(got, 3) }) // from inside a job
	})
	q.add(func() { got = append(got, 2) })
	<-q.ready
	q.run()
	if !slices.Equal(got, []int{1, 2, 3}) {
		t.Errorf("ran %v", got)
	}
}
