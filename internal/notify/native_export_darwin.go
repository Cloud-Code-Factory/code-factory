//go:build darwin && cgo

package notify

/*
#include <stdint.h>
#include <stdlib.h>
*/
import "C"

import (
	"errors"
	"runtime/cgo"
	"unsafe"
)

// cfnClicked is the delegate's click: job is the notification's job, "" for the console.
//
//export cfnClicked
func cfnClicked(job *C.char) { clicked(Target{Job: C.GoString(job)}) }

// cfnDone is a post's outcome: err (malloc'd, freed here) or NULL, to the channel behind the handle done.
//
//export cfnDone
func cfnDone(done C.uintptr_t, err *C.char) {
	h := cgo.Handle(done)
	ch := h.Value().(chan error)
	h.Delete()
	var e error
	if err != nil {
		e = errors.New(C.GoString(err))
		C.free(unsafe.Pointer(err))
	}
	ch <- e
}
