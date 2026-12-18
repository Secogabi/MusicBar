package main

import (
	"strconv"
	"testing"
)

func TestMetadata(t *testing.T) {
	s := `method return
 variant array [
 dict entry(
 string "xesam:title"
 variant string "Test Song"
 )
 dict entry(
 string "xesam:artist"
 variant array [
 string "Test Artist"
 ]
 )
 dict entry(
 string "mpris:length"
 variant int64 213000000
 )
 ]`
	m := metadata(s)
	d, _ := strconv.ParseFloat(m["mpris:length"], 64)
	if m["xesam:title"] != "Test Song" || m["xesam:artist"] != "Test Artist" || d != 213000000 {
		t.Fatalf("unexpected metadata: %#v", m)
	}
}
func TestNumber(t *testing.T) {
	if number("variant double 0.68") != 0.68 {
		t.Fatal("number")
	}
}
