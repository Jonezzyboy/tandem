package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>

// A nil image restores the bundle icon.
static void setDockIcon(const void *svg, int n) {
	NSImage *img = n ? [[NSImage alloc] initWithData:[NSData dataWithBytes:svg length:n]] : nil;
	dispatch_async(dispatch_get_main_queue(), ^{
		NSApp.applicationIconImage = img;
	});
}
*/
import "C"

import "unsafe"

func setDockIcon(svg []byte) {
	if len(svg) == 0 {
		C.setDockIcon(nil, 0)
		return
	}
	C.setDockIcon(unsafe.Pointer(&svg[0]), C.int(len(svg)))
}
