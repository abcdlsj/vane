//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa

#import <Cocoa/Cocoa.h>
#import <stdlib.h>

static BOOL vaneIsDarkAppearance(int darkOverride) {
	if (darkOverride == 1) return YES;
	if (darkOverride == 0) return NO;
	if (NSApp) {
		NSAppearance *app = [NSApp effectiveAppearance];
		NSAppearanceName match = [app bestMatchFromAppearancesWithNames:@[
			NSAppearanceNameAqua,
			NSAppearanceNameDarkAqua,
		]];
		if ([match isEqualToString:NSAppearanceNameDarkAqua]) {
			return YES;
		}
	}
	NSString *style = [[NSUserDefaults standardUserDefaults] stringForKey:@"AppleInterfaceStyle"];
	return style && [style caseInsensitiveCompare:@"Dark"] == NSOrderedSame;
}

// Constructs the sculpted #3 tri-fin silhouette directly as a crisp CoreGraphics vector
// inside [0..22, 0..22] pt (AppKit y-up), with ~17pt optical span matching native macOS icons.
static NSBezierPath *vaneTriFinPath(CGFloat offsetX, CGFloat offsetY) {
	// SVG 44x44 -> 22x22 pt (scale 0.5, y flipped: y' = 22 - y*0.5), expanded slightly for crisp 17pt optical presence
	// Coordinates directly mapped with generous 2.2pt vertical breathing room inside 22pt menu bar:
	NSBezierPath *p = [NSBezierPath bezierPath];
	// Leading NE apex tip -> upper-right concave flank -> lower-right fin tip -> lower concave arch -> SW wing tip -> NE spine
	[p moveToPoint:NSMakePoint(offsetX + 18.8, offsetY + 18.8)];
	[p curveToPoint:NSMakePoint(offsetX + 18.7, offsetY + 16.2)
	  controlPoint1:NSMakePoint(offsetX + 19.5, offsetY + 18.1)
	  controlPoint2:NSMakePoint(offsetX + 19.4, offsetY + 17.2)];
	[p curveToPoint:NSMakePoint(offsetX + 14.9, offsetY + 9.2)
	  controlPoint1:NSMakePoint(offsetX + 16.8, offsetY + 13.3)
	  controlPoint2:NSMakePoint(offsetX + 15.1, offsetY + 10.7)];
	[p curveToPoint:NSMakePoint(offsetX + 16.4, offsetY + 4.3)
	  controlPoint1:NSMakePoint(offsetX + 14.7, offsetY + 7.7)
	  controlPoint2:NSMakePoint(offsetX + 15.4, offsetY + 6.0)];
	[p curveToPoint:NSMakePoint(offsetX + 15.3, offsetY + 2.8)
	  controlPoint1:NSMakePoint(offsetX + 16.9, offsetY + 3.4)
	  controlPoint2:NSMakePoint(offsetX + 16.3, offsetY + 2.5)];
	[p curveToPoint:NSMakePoint(offsetX + 9.8, offsetY + 6.7)
	  controlPoint1:NSMakePoint(offsetX + 13.5, offsetY + 3.5)
	  controlPoint2:NSMakePoint(offsetX + 11.6, offsetY + 5.7)];
	[p curveToPoint:NSMakePoint(offsetX + 3.6, offsetY + 6.7)
	  controlPoint1:NSMakePoint(offsetX + 8.0, offsetY + 7.6)
	  controlPoint2:NSMakePoint(offsetX + 5.4, offsetY + 7.0)];
	[p curveToPoint:NSMakePoint(offsetX + 3.0, offsetY + 8.4)
	  controlPoint1:NSMakePoint(offsetX + 2.6, offsetY + 6.5)
	  controlPoint2:NSMakePoint(offsetX + 2.2, offsetY + 7.7)];
	[p curveToPoint:NSMakePoint(offsetX + 17.5, offsetY + 18.9)
	  controlPoint1:NSMakePoint(offsetX + 6.5, offsetY + 11.6)
	  controlPoint2:NSMakePoint(offsetX + 12.1, offsetY + 15.5)];
	[p curveToPoint:NSMakePoint(offsetX + 18.8, offsetY + 18.8)
	  controlPoint1:NSMakePoint(offsetX + 18.0, offsetY + 19.2)
	  controlPoint2:NSMakePoint(offsetX + 18.5, offsetY + 19.1)];
	[p closePath];
	return p;
}

static void vaneDrawGradientFin(BOOL sysProxyOn, BOOL tunOn, BOOL isDark, BOOL asTemplate) {
	NSBezierPath *fin = vaneTriFinPath(0.0, 0.0);

	// Standby (both off): clean monochrome template icon at 82% strength (never washed out)
	if (asTemplate || (!sysProxyOn && !tunOn)) {
		[[[NSColor blackColor] colorWithAlphaComponent:0.84] setFill];
		[fin fill];
		return;
	}

	// Base body color matched cleanly to macOS Light / Dark menu bar foreground
	NSColor *baseColor = isDark
		? [NSColor colorWithSRGBRed:0.92 green:0.93 blue:0.95 alpha:0.94]
		: [NSColor colorWithSRGBRed:0.13 green:0.14 blue:0.16 alpha:0.90];

	// Restrained, refined tip accent hues (never neon)
	// System Proxy -> muted emerald-jade | TUN -> refined sapphire-cobalt
	NSColor *proxyTip = isDark
		? [NSColor colorWithSRGBRed:0.24 green:0.84 blue:0.62 alpha:1.0]
		: [NSColor colorWithSRGBRed:0.06 green:0.64 blue:0.44 alpha:1.0];
	NSColor *tunTip = isDark
		? [NSColor colorWithSRGBRed:0.40 green:0.67 blue:0.99 alpha:1.0]
		: [NSColor colorWithSRGBRed:0.15 green:0.44 blue:0.92 alpha:1.0];

	[NSGraphicsContext saveGraphicsState];
	[fin addClip];

	if (sysProxyOn && !tunOn) {
		// Smooth restrained emerald bloom on the top-right apex tip
		NSColor *mid = [baseColor blendedColorWithFraction:0.35 ofColor:proxyTip];
		NSGradient *grad = [[NSGradient alloc] initWithColorsAndLocations:
			baseColor, 0.0,
			baseColor, 0.46,
			mid,       0.72,
			proxyTip,  1.0,
			nil];
		[grad drawFromPoint:NSMakePoint(3.0, 6.5) toPoint:NSMakePoint(19.0, 19.0) options:NSGradientDrawsBeforeStartingLocation | NSGradientDrawsAfterEndingLocation];
		[grad release];
	} else if (tunOn && !sysProxyOn) {
		// Smooth restrained cobalt bloom on the top-right apex tip
		NSColor *mid = [baseColor blendedColorWithFraction:0.38 ofColor:tunTip];
		NSGradient *grad = [[NSGradient alloc] initWithColorsAndLocations:
			baseColor, 0.0,
			baseColor, 0.44,
			mid,       0.70,
			tunTip,    1.0,
			nil];
		[grad drawFromPoint:NSMakePoint(3.0, 6.5) toPoint:NSMakePoint(19.0, 19.0) options:NSGradientDrawsBeforeStartingLocation | NSGradientDrawsAfterEndingLocation];
		[grad release];
	} else {
		// Both System Proxy + TUN active:
		// First lay down base -> cobalt apex gradient along NE axis
		NSColor *midTun = [baseColor blendedColorWithFraction:0.40 ofColor:tunTip];
		NSGradient *topGrad = [[NSGradient alloc] initWithColorsAndLocations:
			baseColor, 0.0,
			baseColor, 0.46,
			midTun,    0.72,
			tunTip,    1.0,
			nil];
		[topGrad drawFromPoint:NSMakePoint(3.0, 6.5) toPoint:NSMakePoint(19.0, 19.0) options:NSGradientDrawsBeforeStartingLocation | NSGradientDrawsAfterEndingLocation];
		[topGrad release];

		// Softly blend restrained emerald onto the lower-right stabilizing corner
		NSGradient *botGrad = [[NSGradient alloc] initWithColorsAndLocations:
			[proxyTip colorWithAlphaComponent:0.95], 0.0,
			[proxyTip colorWithAlphaComponent:0.42], 0.45,
			[proxyTip colorWithAlphaComponent:0.0],  1.0,
			nil];
		[botGrad drawFromPoint:NSMakePoint(16.2, 2.8) toPoint:NSMakePoint(11.0, 9.6) options:0];
		[botGrad release];
	}

	[NSGraphicsContext restoreGraphicsState];
}

// Renders a 2x Retina macOS menu bar icon (22pt or 62pt wide with stacked 2-row speed).
// Sets *isTemplateOut = 1 when standby monochrome template mode can be used, or 0 when
// subtle color tip accents are rendered for active System Proxy / TUN states.
static unsigned char *vaneRenderMenuBarIconPNG(
	int sysProxyOn,
	int tunOn,
	int showSpeed,
	const char *upCStr,
	const char *downCStr,
	int darkOverride,
	int *isTemplateOut,
	int *outLen
) {
	if (outLen) *outLen = 0;
	BOOL hasColor = (sysProxyOn != 0) || (tunOn != 0);
	BOOL asTemplate = !hasColor;
	if (isTemplateOut) *isTemplateOut = asTemplate ? 1 : 0;

	@autoreleasepool {
		BOOL isDark = vaneIsDarkAppearance(darkOverride);
		const CGFloat ptW = showSpeed ? 62.0 : 22.0;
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

		// 1. Draw crisp full-size tri-fin icon in [0..22, 0..22]
		vaneDrawGradientFin(sysProxyOn != 0, tunOn != 0, isDark, asTemplate);

		// 2. Optionally draw ultra-compact two-row stacked speeds in [22..61]
		if (showSpeed) {
			NSMutableParagraphStyle *ps = [[NSMutableParagraphStyle alloc] init];
			[ps setAlignment:NSTextAlignmentRight];
			[ps setLineBreakMode:NSLineBreakByClipping];

			NSFont *font = [NSFont monospacedDigitSystemFontOfSize:8.2 weight:NSFontWeightMedium];
			NSColor *fg = asTemplate
				? [NSColor blackColor]
				: (isDark ? [NSColor colorWithSRGBRed:0.95 green:0.96 blue:0.98 alpha:1.0]
				          : [NSColor colorWithSRGBRed:0.10 green:0.11 blue:0.13 alpha:1.0]);

			NSDictionary *upAttrs = @{
				NSFontAttributeName: font,
				NSForegroundColorAttributeName: [fg colorWithAlphaComponent:0.72],
				NSParagraphStyleAttributeName: ps,
			};
			NSDictionary *downAttrs = @{
				NSFontAttributeName: font,
				NSForegroundColorAttributeName: [fg colorWithAlphaComponent:0.95],
				NSParagraphStyleAttributeName: ps,
			};

			NSString *upStr = upCStr ? [NSString stringWithUTF8String:upCStr] : @"";
			NSString *downStr = downCStr ? [NSString stringWithUTF8String:downCStr] : @"";

			[upStr drawInRect:NSMakeRect(22.0, 10.8, 39.0, 9.8) withAttributes:upAttrs];
			[downStr drawInRect:NSMakeRect(22.0, 1.8, 39.0, 9.8) withAttributes:downAttrs];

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

func renderMenuBarIconPNG(baseIconPNG []byte, sysProxyOn, tunOn, showSpeed bool, upText, downText string) (pngBytes []byte, isTemplate bool) {
	return renderMenuBarIconPNGWithAppearance(baseIconPNG, sysProxyOn, tunOn, showSpeed, upText, downText, -1)
}

func renderMenuBarIconPNGWithAppearance(baseIconPNG []byte, sysProxyOn, tunOn, showSpeed bool, upText, downText string, darkOverride int) ([]byte, bool) {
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

	var isTpl, outLen C.int
	buf := C.vaneRenderMenuBarIconPNG(
		b2i(sysProxyOn),
		b2i(tunOn),
		b2i(showSpeed),
		cUp,
		cDown,
		C.int(darkOverride),
		&isTpl,
		&outLen,
	)
	if buf == nil || outLen <= 0 {
		return baseIconPNG, true
	}
	defer C.free(unsafe.Pointer(buf))
	return C.GoBytes(unsafe.Pointer(buf), outLen), isTpl != 0
}
