package main

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <stdlib.h>

static CFStringRef cfstr(const char *s) {
	return CFStringCreateWithCString(NULL, s, kCFStringEncodingUTF8);
}

static CFMutableDictionaryRef query(const char *service, const char *account) {
	CFMutableDictionaryRef q = CFDictionaryCreateMutable(NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFStringRef s = cfstr(service), a = cfstr(account);
	CFDictionarySetValue(q, kSecClass, kSecClassGenericPassword);
	CFDictionarySetValue(q, kSecAttrService, s);
	CFDictionarySetValue(q, kSecAttrAccount, a);
	CFRelease(s);
	CFRelease(a);
	return q;
}

// keychainGet copies the password into *out (malloc'd, caller frees) and
// returns the OSStatus.
static OSStatus keychainGet(const char *service, const char *account, char **out) {
	CFMutableDictionaryRef q = query(service, account);
	CFDictionarySetValue(q, kSecReturnData, kCFBooleanTrue);
	CFDictionarySetValue(q, kSecMatchLimit, kSecMatchLimitOne);
	CFTypeRef data = NULL;
	OSStatus st = SecItemCopyMatching(q, &data);
	CFRelease(q);
	if (st != errSecSuccess) return st;
	CFIndex n = CFDataGetLength(data);
	*out = malloc(n + 1);
	memcpy(*out, CFDataGetBytePtr(data), n);
	(*out)[n] = 0;
	CFRelease(data);
	return st;
}

static OSStatus keychainSet(const char *service, const char *account, const char *secret) {
	CFMutableDictionaryRef q = query(service, account);
	CFDataRef data = CFDataCreate(NULL, (const UInt8 *)secret, strlen(secret));
	CFMutableDictionaryRef attrs = CFDictionaryCreateMutable(NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionarySetValue(attrs, kSecValueData, data);
	OSStatus st = SecItemUpdate(q, attrs);
	if (st == errSecItemNotFound) {
		CFDictionarySetValue(q, kSecValueData, data);
		st = SecItemAdd(q, NULL);
	}
	CFRelease(attrs);
	CFRelease(data);
	CFRelease(q);
	return st;
}

static OSStatus keychainDelete(const char *service, const char *account) {
	CFMutableDictionaryRef q = query(service, account);
	OSStatus st = SecItemDelete(q);
	CFRelease(q);
	return st;
}

static char *statusMessage(OSStatus st) {
	CFStringRef msg = SecCopyErrorMessageString(st, NULL);
	if (msg == NULL) return NULL;
	CFIndex n = CFStringGetMaximumSizeForEncoding(CFStringGetLength(msg), kCFStringEncodingUTF8) + 1;
	char *buf = malloc(n);
	CFStringGetCString(msg, buf, n, kCFStringEncodingUTF8);
	CFRelease(msg);
	return buf;
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// keychainGet is the generic password saved for service and account, or ""
// when there is none.
func keychainGet(service, account string) string {
	cs, ca := C.CString(service), C.CString(account)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(ca))
	var out *C.char
	if C.keychainGet(cs, ca, &out) != C.errSecSuccess {
		return ""
	}
	defer C.free(unsafe.Pointer(out))
	return C.GoString(out)
}

func keychainSet(service, account, secret string) error {
	cs, ca, cv := C.CString(service), C.CString(account), C.CString(secret)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(ca))
	defer C.free(unsafe.Pointer(cv))
	return keychainError(C.keychainSet(cs, ca, cv))
}

func keychainError(st C.OSStatus) error {
	if st == C.errSecSuccess {
		return nil
	}
	if msg := C.statusMessage(st); msg != nil {
		defer C.free(unsafe.Pointer(msg))
		return fmt.Errorf("keychain: %s", C.GoString(msg))
	}
	return fmt.Errorf("keychain: status %d", int(st))
}

// keychainDelete removes a saved password; one that isn't there is no error.
func keychainDelete(service, account string) error {
	cs, ca := C.CString(service), C.CString(account)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(ca))
	st := C.keychainDelete(cs, ca)
	if st == C.errSecItemNotFound {
		return nil
	}
	return keychainError(st)
}
