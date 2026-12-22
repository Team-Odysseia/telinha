package protocol

import (
	"encoding/json"
	"testing"
)

func TestMakeStreamMessagesRoundTrip(t *testing.T) {
	b, _ := json.Marshal(Make(TypeWatchOffer, WatchOffer{StreamID: "s", Offer: "o"}))
	if got, want := string(b), `{"type":"watch_offer","payload":{"streamId":"s","offer":"o"}}`; got != want {
		t.Fatalf("watch_offer\n got  %s\n want %s", got, want)
	}
	b, _ = json.Marshal(Error{Code: "x", Message: "m", Ref: "s"})
	if got, want := string(b), `{"code":"x","message":"m","ref":"s"}`; got != want {
		t.Fatalf("error\n got  %s\n want %s", got, want)
	}
	b, _ = json.Marshal(Error{Code: "x", Message: "m"})
	if got, want := string(b), `{"code":"x","message":"m"}`; got != want {
		t.Fatalf("error sem ref\n got  %s\n want %s", got, want)
	}
	b, _ = json.Marshal(StreamStart{Offer: "o", VideoMid: "0"})
	if got, want := string(b), `{"offer":"o","videoMid":"0"}`; got != want {
		t.Fatalf("stream_start\n got  %s\n want %s", got, want)
	}
}
