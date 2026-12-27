//go:build darwin && !ios && !purego && cgo

package main

/*
#cgo CFLAGS: -x objective-c -mmacosx-version-min=12.0
#cgo LDFLAGS: -framework Foundation -mmacosx-version-min=12.0
#import <Foundation/Foundation.h>

// The quit Apple event of a logout, restart or shutdown says why in
// kAEQuitReason ('why?', AERegistry.h). Any other way to quit has none.
static int orchSessionEnding(void) {
	NSAppleEventDescriptor *event = [[NSAppleEventManager sharedAppleEventManager] currentAppleEvent];
	switch ([[event attributeDescriptorForKeyword:'why?'] typeCodeValue]) {
	case 'logo': // kAELogOut
	case 'rlgo': // kAEReallyLogOut
	case 'rest': // kAERestart
	case 'rrst': // kAEShowRestartDialog
	case 'shut': // kAEShutDown
	case 'rsdn': // kAEShowShutdownDialog
		return 1;
	}
	return 0;
}
*/
import "C"

// sessionEnding says whether the quit being asked for is the computer's
// session ending. It is asked from ShouldQuit, on the main thread, where the
// event that asked is the current one.
func sessionEnding() bool { return C.orchSessionEnding() != 0 }
