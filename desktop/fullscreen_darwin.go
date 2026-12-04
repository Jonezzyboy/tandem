package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>

// The inset titlebar comes from an empty toolbar, which macOS keeps on screen
// in full screen as an opaque bar; hidden, the titlebar slides in with the
// menu bar instead.
static void hideToolbarInFullScreen(void) {
	NSNotificationCenter *nc = [NSNotificationCenter defaultCenter];
	[nc addObserverForName:NSWindowWillEnterFullScreenNotification object:nil queue:nil usingBlock:^(NSNotification *n) {
		((NSWindow *)n.object).toolbar.visible = NO;
	}];
	[nc addObserverForName:NSWindowDidExitFullScreenNotification object:nil queue:nil usingBlock:^(NSNotification *n) {
		((NSWindow *)n.object).toolbar.visible = YES;
	}];
}
*/
import "C"

func hideToolbarInFullScreen() {
	C.hideToolbarInFullScreen()
}
