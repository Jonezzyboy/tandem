package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
#include <stdlib.h>

// bookmarkCreate returns the security-scoped bookmark for path, malloc'd, its
// length in *n; NULL with *errOut set when macOS refuses.
static void *bookmarkCreate(const char *path, int *n, char **errOut) {
	@autoreleasepool {
		NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path] isDirectory:YES];
		NSError *err = nil;
		NSData *data = [url bookmarkDataWithOptions:NSURLBookmarkCreationWithSecurityScope
		             includingResourceValuesForKeys:nil relativeToURL:nil error:&err];
		if (data == nil) {
			*errOut = strdup(err.localizedDescription.UTF8String);
			return NULL;
		}
		*n = (int)data.length;
		void *out = malloc(data.length);
		memcpy(out, data.bytes, data.length);
		return out;
	}
}

// bookmarkOpen resolves a bookmark and starts access to its folder for the
// rest of the process's life. It returns the folder's current path, malloc'd,
// and sets *stale when the bookmark should be made again.
static char *bookmarkOpen(const void *bytes, int n, int *stale, char **errOut) {
	@autoreleasepool {
		NSData *data = [NSData dataWithBytes:bytes length:n];
		BOOL isStale = NO;
		NSError *err = nil;
		NSURL *url = [NSURL URLByResolvingBookmarkData:data options:NSURLBookmarkResolutionWithSecurityScope
		                                 relativeToURL:nil bookmarkDataIsStale:&isStale error:&err];
		if (url == nil) {
			*errOut = strdup(err.localizedDescription.UTF8String);
			return NULL;
		}
		if (![url startAccessingSecurityScopedResource]) {
			*errOut = strdup("macOS refused access to the folder");
			return NULL;
		}
		*stale = isStale;
		return strdup(url.path.UTF8String);
	}
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

// bookmarkCreate must run while the app can reach path, such as right after
// the user picks it in an open dialog.
func bookmarkCreate(path string) ([]byte, error) {
	cp := C.CString(path)
	defer C.free(unsafe.Pointer(cp))
	var n C.int
	var cerr *C.char
	p := C.bookmarkCreate(cp, &n, &cerr)
	if p == nil {
		defer C.free(unsafe.Pointer(cerr))
		return nil, errors.New(C.GoString(cerr))
	}
	defer C.free(p)
	return C.GoBytes(p, n), nil
}

func bookmarkOpen(data []byte) (path string, stale bool, err error) {
	if len(data) == 0 {
		return "", false, errors.New("empty bookmark")
	}
	var cstale C.int
	var cerr *C.char
	p := C.bookmarkOpen(unsafe.Pointer(&data[0]), C.int(len(data)), &cstale, &cerr)
	if p == nil {
		defer C.free(unsafe.Pointer(cerr))
		return "", false, errors.New(C.GoString(cerr))
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p), cstale != 0, nil
}
