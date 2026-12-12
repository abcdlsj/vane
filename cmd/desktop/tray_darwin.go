//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa

#import <Cocoa/Cocoa.h>
#import <stdlib.h>

// Renders a 2x Retina macOS menu bar template image combining the Vane icon
// with an ultra-compact two-row stacked upload/download speed indicator.
static unsigned char *vaneRenderCompactSpeedTrayPNG(
	const void *iconBytes,
	int iconLen,
	const char *upCStr,
	const char *downCStr,
	int *outLen
) {
	if (outLen) *outLen = 0;
	@autoreleasepool {
		const CGFloat ptW = 64.0;
		const CGFloat ptH = 22.0;
		const NSInteger pxW = 128;
		const NSInteger pxH = 44;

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

		// 1. Draw base 18x18pt template icon on the left
		if (iconBytes && iconLen > 0) {
			NSData *iconData = [NSData dataWithBytes:iconBytes length:(NSUInteger)iconLen];
			NSImage *iconImg = [[NSImage alloc] initWithData:iconData];
			if (iconImg) {
				[iconImg drawInRect:NSMakeRect(1.0, 2.0, 18.0, 18.0)
				           fromRect:NSZeroRect
				          operation:NSCompositingOperationSourceOver
				           fraction:1.0];
				[iconImg release];
			}
		}

		// 2. Draw crisp two-row stacked tabular digits (top: upload, bottom: download)
		NSMutableParagraphStyle *ps = [[NSMutableParagraphStyle alloc] init];
		[ps setAlignment:NSTextAlignmentRight];
		[ps setLineBreakMode:NSLineBreakByClipping];

		NSFont *font = [NSFont monospacedDigitSystemFontOfSize:8.5 weight:NSFontWeightMedium];
		NSDictionary *upAttrs = @{
			NSFontAttributeName: font,
			NSForegroundColorAttributeName: [[NSColor blackColor] colorWithAlphaComponent:0.78],
			NSParagraphStyleAttributeName: ps,
		};
		NSDictionary *downAttrs = @{
			NSFontAttributeName: font,
			NSForegroundColorAttributeName: [NSColor blackColor],
			NSParagraphStyleAttributeName: ps,
		};

		NSString *upStr = upCStr ? [NSString stringWithUTF8String:upCStr] : @"";
		NSString *downStr = downCStr ? [NSString stringWithUTF8String:downCStr] : @"";

		// AppKit default flipped=NO: y increases upward inside [0..22]
		[upStr drawInRect:NSMakeRect(20.0, 10.5, 43.0, 10.5) withAttributes:upAttrs];
		[downStr drawInRect:NSMakeRect(20.0, 1.0, 43.0, 10.5) withAttributes:downAttrs];

		[ps release];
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

func renderCompactSpeedTrayPNG(baseIconPNG []byte, upText, downText string) []byte {
	var iconPtr unsafe.Pointer
	if len(baseIconPNG) > 0 {
		iconPtr = unsafe.Pointer(&baseIconPNG[0])
	}
	cUp := C.CString(upText)
	cDown := C.CString(downText)
	defer C.free(unsafe.Pointer(cUp))
	defer C.free(unsafe.Pointer(cDown))

	var outLen C.int
	buf := C.vaneRenderCompactSpeedTrayPNG(iconPtr, C.int(len(baseIconPNG)), cUp, cDown, &outLen)
	if buf == nil || outLen <= 0 {
		return baseIconPNG
	}
	defer C.free(unsafe.Pointer(buf))
	return C.GoBytes(unsafe.Pointer(buf), outLen)
}
