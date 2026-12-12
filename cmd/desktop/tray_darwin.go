//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa

#import <Cocoa/Cocoa.h>
#import <stdlib.h>

static void vaneDrawStateIcon(
	const void *iconBytes,
	int iconLen,
	BOOL sysProxyOn,
	BOOL tunOn
) {
	NSImage *iconImg = nil;
	if (iconBytes && iconLen > 0) {
		NSData *iconData = [NSData dataWithBytes:iconBytes length:(NSUInteger)iconLen];
		iconImg = [[NSImage alloc] initWithData:iconData];
	}

	if (!sysProxyOn && !tunOn) {
		// Standby (both off): muted 34% opacity, Apple HIG 16pt box
		if (iconImg) {
			[iconImg drawInRect:NSMakeRect(2.0, 3.0, 16.0, 16.0)
			           fromRect:NSZeroRect
			          operation:NSCompositingOperationSourceOver
			           fraction:0.34];
		}
	} else if (sysProxyOn && !tunOn) {
		// System Proxy active only: full-contrast crisp 16.5pt box matching native macOS icons
		if (iconImg) {
			[iconImg drawInRect:NSMakeRect(1.75, 2.75, 16.5, 16.5)
			           fromRect:NSZeroRect
			          operation:NSCompositingOperationSourceOver
			           fraction:1.0];
		}
	} else {
		// TUN active (full tunnel encapsulation): refined 17.5x16pt tunnel frame matching native macOS badge height
		NSBezierPath *frame = [NSBezierPath bezierPathWithRoundedRect:NSMakeRect(1.25, 3.0, 17.5, 16.0)
		                                                      xRadius:4.0
		                                                      yRadius:4.0];
		[frame setLineWidth:1.15];
		[[[NSColor blackColor] colorWithAlphaComponent:0.90] setStroke];
		[frame stroke];

		if (iconImg) {
			[iconImg drawInRect:NSMakeRect(4.0, 5.0, 12.0, 12.0)
			           fromRect:NSZeroRect
			          operation:NSCompositingOperationSourceOver
			           fraction:1.0];
		}

		// Both System Proxy + TUN active: clean knocked-out corner dot at bottom-right
		if (sysProxyOn) {
			NSBezierPath *halo = [NSBezierPath bezierPathWithOvalInRect:NSMakeRect(14.6, 1.4, 5.6, 5.6)];
			[[NSColor clearColor] setFill];
			[NSGraphicsContext currentContext].compositingOperation = NSCompositingOperationCopy;
			[halo fill];
			[NSGraphicsContext currentContext].compositingOperation = NSCompositingOperationSourceOver;

			NSBezierPath *dot = [NSBezierPath bezierPathWithOvalInRect:NSMakeRect(15.7, 2.5, 3.4, 3.4)];
			[[NSColor blackColor] setFill];
			[dot fill];
		}
	}

	if (iconImg) {
		[iconImg release];
	}
}

// Renders a 2x Retina macOS menu bar template image reflecting live System Proxy & TUN state,
// sized strictly to Apple HIG optical scale (15-16pt mark inside 22pt menu bar height).
static unsigned char *vaneRenderMenuBarTemplatePNG(
	const void *iconBytes,
	int iconLen,
	int sysProxyOn,
	int tunOn,
	int showSpeed,
	const char *upCStr,
	const char *downCStr,
	int *outLen
) {
	if (outLen) *outLen = 0;
	@autoreleasepool {
		const CGFloat ptW = showSpeed ? 60.0 : 20.0;
		const CGFloat ptH = 22.0;
		const NSInteger pxW = (NSInteger)(ptW * 2.0);
		const NSInteger pxH = (NSInteger)(ptH * 2.0);

		NSBitmapImageRep *rep = [[NSBitmapImageRep alloc]
			initWithBitmapDataPlanes:NULL
			pixelsWide:pxW
			pixelsHigh:pxH
			bitsPerSample:8
			samplesPerPixel:4
			hasAlpha:YES
			isPlanar:NO
			colorSpaceName:NSCalibratedRGBColorSpace
			bytesPerRow:0
			bitsPerPixel:0];
		if (!rep) {
			return NULL;
		}
		[rep setSize:NSMakeSize(ptW, ptH)];

		NSGraphicsContext *ctx = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
		if (!ctx) {
			[rep release];
			return NULL;
		}
		[NSGraphicsContext saveGraphicsState];
		[NSGraphicsContext setCurrentContext:ctx];
		[ctx setShouldAntialias:YES];
		[ctx setImageInterpolation:NSImageInterpolationHigh];

		[[NSColor clearColor] set];
		NSRectFill(NSMakeRect(0, 0, ptW, ptH));

		// 1. Draw state-aware icon in [0..20, 0..22]
		vaneDrawStateIcon(iconBytes, iconLen, sysProxyOn != 0, tunOn != 0);

		// 2. Optionally draw ultra-compact two-row stacked tabular speeds in [20..59]
		if (showSpeed) {
			NSMutableParagraphStyle *ps = [[NSMutableParagraphStyle alloc] init];
			[ps setAlignment:NSTextAlignmentRight];
			[ps setLineBreakMode:NSLineBreakByClipping];

			NSFont *font = [NSFont monospacedDigitSystemFontOfSize:8.0 weight:NSFontWeightMedium];
			CGFloat textAlpha = (sysProxyOn || tunOn) ? 1.0 : 0.45;
			NSDictionary *upAttrs = @{
				NSFontAttributeName: font,
				NSForegroundColorAttributeName: [[NSColor blackColor] colorWithAlphaComponent:0.75 * textAlpha],
				NSParagraphStyleAttributeName: ps,
			};
			NSDictionary *downAttrs = @{
				NSFontAttributeName: font,
				NSForegroundColorAttributeName: [[NSColor blackColor] colorWithAlphaComponent:textAlpha],
				NSParagraphStyleAttributeName: ps,
			};

			NSString *upStr = upCStr ? [NSString stringWithUTF8String:upCStr] : @"";
			NSString *downStr = downCStr ? [NSString stringWithUTF8String:downCStr] : @"";

			// AppKit non-flipped y increases upward in [0..22]
			[upStr drawInRect:NSMakeRect(20.0, 10.8, 39.0, 9.8) withAttributes:upAttrs];
			[downStr drawInRect:NSMakeRect(20.0, 1.8, 39.0, 9.8) withAttributes:downAttrs];

			[ps release];
		}

		[NSGraphicsContext restoreGraphicsState];

		NSData *png = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
		[rep release];
		if (!png || [png length] == 0) {
			return NULL;
		}
		NSUInteger len = [png length];
		unsigned char *buf = (unsigned char *)malloc(len);
		if (!buf) {
			return NULL;
		}
		memcpy(buf, [png bytes], len);
		if (outLen) *outLen = (int)len;
		return buf;
	}
}
*/
import "C"

import "unsafe"

func renderMenuBarTemplatePNG(baseIconPNG []byte, sysProxyOn, tunOn, showSpeed bool, upText, downText string) []byte {
	var iconPtr unsafe.Pointer
	if len(baseIconPNG) > 0 {
		iconPtr = unsafe.Pointer(&baseIconPNG[0])
	}
	cUp := C.CString(upText)
	cDown := C.CString(downText)
	defer C.free(unsafe.Pointer(cUp))
	defer C.free(unsafe.Pointer(cDown))

	b2i := func(v bool) C.int {
		if v {
			return 1
		}
		return 0
	}

	var outLen C.int
	buf := C.vaneRenderMenuBarTemplatePNG(
		iconPtr,
		C.int(len(baseIconPNG)),
		b2i(sysProxyOn),
		b2i(tunOn),
		b2i(showSpeed),
		cUp,
		cDown,
		&outLen,
	)
	if buf == nil || outLen <= 0 {
		return baseIconPNG
	}
	defer C.free(unsafe.Pointer(buf))
	return C.GoBytes(unsafe.Pointer(buf), outLen)
}
