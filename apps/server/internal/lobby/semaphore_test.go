package lobby

import (
	"runtime"
	"testing"
	"time"
)

func TestArgonConcurrencyIsBounded(t *testing.T) {
	h, _ := HashPassword("x")
	if cap(argonSlots) != runtime.NumCPU() {
		t.Fatalf("slots = %d, want %d", cap(argonSlots), runtime.NumCPU())
	}
	for i := 0; i < cap(argonSlots); i++ {
		argonSlots <- struct{}{}
	}
	done := make(chan bool)
	go func() { done <- VerifyPassword(h, "x") }()
	select {
	case <-done:
		t.Fatal("VerifyPassword rodou com todos os slots ocupados")
	case <-time.After(100 * time.Millisecond):
	}
	<-argonSlots
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("senha certa não conferiu")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("VerifyPassword não rodou depois de liberar um slot")
	}
	for i := 0; i < cap(argonSlots)-1; i++ {
		<-argonSlots
	}
}
