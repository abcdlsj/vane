//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa

#import <Cocoa/Cocoa.h>
#import <stdlib.h>
#import <math.h>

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
// inside [0..20, 0..22] pt (AppKit y-up), with ~13.85pt optical span matching native macOS icons.
static NSBezierPath *vaneTriFinPath(CGFloat offsetX, CGFloat offsetY) {
	NSBezierPath *p = [NSBezierPath bezierPath];
	[p moveToPoint:NSMakePoint(18.8, 18.8)];
	[p curveToPoint:NSMakePoint(18.7, 16.2)
	  controlPoint1:NSMakePoint(19.5, 18.1)
	  controlPoint2:NSMakePoint(19.4, 17.2)];
	[p curveToPoint:NSMakePoint(14.9, 9.2)
	  controlPoint1:NSMakePoint(16.8, 13.3)
	  controlPoint2:NSMakePoint(15.1, 10.7)];
	[p curveToPoint:NSMakePoint(16.4, 4.3)
	  controlPoint1:NSMakePoint(14.7, 7.7)
	  controlPoint2:NSMakePoint(15.4, 6.0)];
	[p curveToPoint:NSMakePoint(15.3, 2.8)
	  controlPoint1:NSMakePoint(16.9, 3.4)
	  controlPoint2:NSMakePoint(16.3, 2.5)];
	[p curveToPoint:NSMakePoint(9.8, 6.7)
	  controlPoint1:NSMakePoint(13.5, 3.5)
	  controlPoint2:NSMakePoint(11.6, 5.7)];
	[p curveToPoint:NSMakePoint(3.6, 6.7)
	  controlPoint1:NSMakePoint(8.0, 7.6)
	  controlPoint2:NSMakePoint(5.4, 7.0)];
	[p curveToPoint:NSMakePoint(3.0, 8.4)
	  controlPoint1:NSMakePoint(2.6, 6.5)
	  controlPoint2:NSMakePoint(2.2, 7.7)];
	[p curveToPoint:NSMakePoint(17.5, 18.9)
	  controlPoint1:NSMakePoint(6.5, 11.6)
	  controlPoint2:NSMakePoint(12.1, 15.5)];
	[p curveToPoint:NSMakePoint(18.8, 18.8)
	  controlPoint1:NSMakePoint(18.0, 19.2)
	  controlPoint2:NSMakePoint(18.5, 19.1)];
	[p closePath];

	NSAffineTransform *xf = [NSAffineTransform transform];
	[xf translateXBy:offsetX + 10.0 yBy:offsetY + 11.0];
	[xf scaleBy:0.82];
	[xf translateXBy:-11.0 yBy:-11.0];
	[p transformUsingAffineTransform:xf];
	return p;
}

static void vaneDrawGradientFin(BOOL sysProxyOn, BOOL tunOn, BOOL isDark, BOOL asTemplate) {
	NSBezierPath *fin = vaneTriFinPath(0.0, 0.0);

	// Standby (both off): clean monochrome template icon at 84% strength
	if (asTemplate || (!sysProxyOn && !tunOn)) {
		[[[NSColor blackColor] colorWithAlphaComponent:0.84] setFill];
		[fin fill];
		return;
	}

	NSColor *baseColor = isDark
		? [NSColor colorWithSRGBRed:0.92 green:0.93 blue:0.95 alpha:0.94]
		: [NSColor colorWithSRGBRed:0.13 green:0.14 blue:0.16 alpha:0.90];

	NSColor *proxyTip = isDark
		? [NSColor colorWithSRGBRed:0.24 green:0.84 blue:0.62 alpha:1.0]
		: [NSColor colorWithSRGBRed:0.06 green:0.64 blue:0.44 alpha:1.0];
	NSColor *tunTip = isDark
		? [NSColor colorWithSRGBRed:0.40 green:0.67 blue:0.99 alpha:1.0]
		: [NSColor colorWithSRGBRed:0.15 green:0.44 blue:0.92 alpha:1.0];

	[NSGraphicsContext saveGraphicsState];
	[fin addClip];

	if (sysProxyOn && !tunOn) {
		NSColor *mid = [baseColor blendedColorWithFraction:0.35 ofColor:proxyTip];
		NSGradient *grad = [[NSGradient alloc] initWithColorsAndLocations:
			baseColor, 0.0,
			baseColor, 0.46,
			mid,       0.72,
			proxyTip,  1.0,
			nil];
		[grad drawFromPoint:NSMakePoint(3.4, 7.2) toPoint:NSMakePoint(16.6, 17.6) options:NSGradientDrawsBeforeStartingLocation | NSGradientDrawsAfterEndingLocation];
		[grad release];
	} else if (tunOn && !sysProxyOn) {
		NSColor *mid = [baseColor blendedColorWithFraction:0.38 ofColor:tunTip];
		NSGradient *grad = [[NSGradient alloc] initWithColorsAndLocations:
			baseColor, 0.0,
			baseColor, 0.44,
			mid,       0.70,
			tunTip,    1.0,
			nil];
		[grad drawFromPoint:NSMakePoint(3.4, 7.2) toPoint:NSMakePoint(16.6, 17.6) options:NSGradientDrawsBeforeStartingLocation | NSGradientDrawsAfterEndingLocation];
		[grad release];
	} else {
		NSColor *midTun = [baseColor blendedColorWithFraction:0.40 ofColor:tunTip];
		NSGradient *topGrad = [[NSGradient alloc] initWithColorsAndLocations:
			baseColor, 0.0,
			baseColor, 0.46,
			midTun,    0.72,
			tunTip,    1.0,
			nil];
		[topGrad drawFromPoint:NSMakePoint(3.4, 7.2) toPoint:NSMakePoint(16.6, 17.6) options:NSGradientDrawsBeforeStartingLocation | NSGradientDrawsAfterEndingLocation];
		[topGrad release];

		NSGradient *botGrad = [[NSGradient alloc] initWithColorsAndLocations:
			[proxyTip colorWithAlphaComponent:0.95], 0.0,
			[proxyTip colorWithAlphaComponent:0.42], 0.45,
			[proxyTip colorWithAlphaComponent:0.0],  1.0,
			nil];
		[botGrad drawFromPoint:NSMakePoint(14.4, 4.2) toPoint:NSMakePoint(10.0, 9.8) options:0];
		[botGrad release];
	}

	[NSGraphicsContext restoreGraphicsState];
}

// Draws a crisp vector micro-chevron (up or down) centered at (cx, cy) — much cleaner
// and better aligned than Unicode arrows in tiny stacked menu bar readouts.
static void vaneDrawMicroChevron(CGFloat cx, CGFloat cy, BOOL up, NSColor *color) {
	NSBezierPath *chev = [NSBezierPath bezierPath];
	const CGFloat halfW = 2.15;
	const CGFloat halfH = 1.25;
	if (up) {
		[chev moveToPoint:NSMakePoint(cx - halfW, cy - halfH)];
		[chev lineToPoint:NSMakePoint(cx, cy + halfH)];
		[chev lineToPoint:NSMakePoint(cx + halfW, cy - halfH)];
	} else {
		[chev moveToPoint:NSMakePoint(cx - halfW, cy + halfH)];
		[chev lineToPoint:NSMakePoint(cx, cy - halfH)];
		[chev lineToPoint:NSMakePoint(cx + halfW, cy + halfH)];
	}
	[chev setLineWidth:1.05];
	[chev setLineCapStyle:NSLineCapStyleRound];
	[chev setLineJoinStyle:NSLineJoinStyleRound];
	[color setStroke];
	[chev stroke];
}

// mode: 0 = icon only, 1 = stacked 2-row speed, 2 = compact refined latency
static unsigned char *vaneRenderMenuBarIconPNG(
	int sysProxyOn,
	int tunOn,
	int mode,
	const char *primaryCStr,
	const char *secondaryCStr,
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
		NSColor *fg = asTemplate
			? [NSColor blackColor]
			: (isDark ? [NSColor colorWithSRGBRed:0.95 green:0.96 blue:0.98 alpha:1.0]
			          : [NSColor colorWithSRGBRed:0.10 green:0.11 blue:0.13 alpha:1.0]);

		NSString *primaryStr = primaryCStr ? [NSString stringWithUTF8String:primaryCStr] : @"";
		NSString *secondaryStr = secondaryCStr ? [NSString stringWithUTF8String:secondaryCStr] : @"";

		// Prepare typography & measure dynamic width for latency mode before creating canvas
		NSFont *regionFont = nil;
		NSFont *rttFont = nil;
		NSFont *unitFont = nil;
		NSDictionary *regionAttrs = nil;
		NSDictionary *rttAttrs = nil;
		NSDictionary *unitAttrs = nil;
		BOOL hasRegion = NO;
		BOOL hasNumericRTT = NO;
		CGFloat regionW = 0.0;
		CGFloat rttW = 0.0;
		CGFloat unitW = 0.0;

		const CGFloat ptH = 22.0;
		CGFloat ptW = 20.0;

		if (mode == 1) {
			// Compact yet uncramped 2-row speed layout with strict 2-column [number | unit] alignment:
			// [0..19] icon | [19..23.5] air | [23.5..27.5] chevron | [29..51.5] right-aligned num | [52.2..60.5] left-aligned unit | [60.5..62] pad
			ptW = 62.0;
		} else if (mode == 2) {
			regionFont = [NSFont systemFontOfSize:10.0 weight:NSFontWeightSemibold];
			rttFont = [NSFont monospacedDigitSystemFontOfSize:11.5 weight:NSFontWeightMedium];
			unitFont = [NSFont systemFontOfSize:9.5 weight:NSFontWeightMedium];

			regionAttrs = @{
				NSFontAttributeName: regionFont,
				NSForegroundColorAttributeName: [fg colorWithAlphaComponent:0.56],
			};
			rttAttrs = @{
				NSFontAttributeName: rttFont,
				NSForegroundColorAttributeName: [fg colorWithAlphaComponent:0.94],
			};
			unitAttrs = @{
				NSFontAttributeName: unitFont,
				NSForegroundColorAttributeName: [fg colorWithAlphaComponent:0.54],
			};

			hasRegion = [primaryStr length] > 0;
			hasNumericRTT = ([secondaryStr length] > 0 && ![secondaryStr isEqualToString:@"—"] && ![secondaryStr isEqualToString:@"!"]);

			CGFloat x = 24.0; // [0..19] icon + 5pt clean air
			if (hasRegion) {
				regionW = ceil([primaryStr sizeWithAttributes:regionAttrs].width);
				x += regionW + 4.0; // crisp breathing room between region and RTT
			}
			if (hasNumericRTT) {
				rttW = ceil([secondaryStr sizeWithAttributes:rttAttrs].width);
				unitW = ceil([@"ms" sizeWithAttributes:unitAttrs].width);
				// Reserve at least 3-digit trailing slot so 42ms -> 128ms never jitters the menu bar,
				// while keeping HK and 42 tightly paired with zero awkward chasm.
				CGFloat minDigits = ceil([@"888" sizeWithAttributes:rttAttrs].width);
				CGFloat slotW = fmax(rttW, minDigits);
				x += slotW + 1.0 + unitW;
			} else {
				NSString *fallback = [secondaryStr length] > 0 ? secondaryStr : @"—";
				rttW = ceil([fallback sizeWithAttributes:rttAttrs].width);
				x += rttW;
			}
			ptW = ceil(x + 2.0);
		}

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

		// 1. Draw crisp full-size tri-fin icon in [0..20, 0..22]
		vaneDrawGradientFin(sysProxyOn != 0, tunOn != 0, isDark, asTemplate);

		// 2. Render speed or latency readout
		if (mode == 1) {
			NSMutableParagraphStyle *rightPS = [[NSMutableParagraphStyle alloc] init];
			[rightPS setAlignment:NSTextAlignmentRight];
			[rightPS setLineBreakMode:NSLineBreakByClipping];

			NSMutableParagraphStyle *leftPS = [[NSMutableParagraphStyle alloc] init];
			[leftPS setAlignment:NSTextAlignmentLeft];
			[leftPS setLineBreakMode:NSLineBreakByClipping];

			NSFont *numFont = [NSFont monospacedDigitSystemFontOfSize:8.6 weight:NSFontWeightMedium];
			NSFont *uFont = [NSFont systemFontOfSize:8.0 weight:NSFontWeightMedium];

			NSColor *upNumColor = [fg colorWithAlphaComponent:0.64];
			NSColor *upUnitColor = [fg colorWithAlphaComponent:0.48];
			NSColor *downNumColor = [fg colorWithAlphaComponent:0.95];
			NSColor *downUnitColor = [fg colorWithAlphaComponent:0.66];

			NSDictionary *upNumAttrs = @{
				NSFontAttributeName: numFont,
				NSForegroundColorAttributeName: upNumColor,
				NSParagraphStyleAttributeName: rightPS,
			};
			NSDictionary *upUnitAttrs = @{
				NSFontAttributeName: uFont,
				NSForegroundColorAttributeName: upUnitColor,
				NSParagraphStyleAttributeName: leftPS,
			};
			NSDictionary *downNumAttrs = @{
				NSFontAttributeName: numFont,
				NSForegroundColorAttributeName: downNumColor,
				NSParagraphStyleAttributeName: rightPS,
			};
			NSDictionary *downUnitAttrs = @{
				NSFontAttributeName: uFont,
				NSForegroundColorAttributeName: downUnitColor,
				NSParagraphStyleAttributeName: leftPS,
			};

			void (^drawSpeedRow)(NSString *, CGFloat, NSDictionary *, NSDictionary *) = ^(NSString *str, CGFloat y, NSDictionary *nAttrs, NSDictionary *uAttrs) {
				NSString *numPart = str;
				NSString *unitPart = @"";
				if ([str length] >= 2) {
					unichar last = [str characterAtIndex:[str length] - 1];
					if (last == 'B' || last == 'K' || last == 'M' || last == 'G') {
						numPart = [str substringToIndex:[str length] - 1];
						unitPart = [str substringFromIndex:[str length] - 1];
					}
				}
				// Align both number and unit on the same optical baseline in fixed columns
				[numPart drawInRect:NSMakeRect(29.0, y, 22.5, 9.6) withAttributes:nAttrs];
				if ([unitPart length] > 0) {
					[unitPart drawInRect:NSMakeRect(52.3, y - 0.3, 8.5, 9.6) withAttributes:uAttrs];
				}
			};

			// Top row (upload) & bottom row (download) with clean air between rows
			// and micro-chevrons optically centered on each row's cap-height midline.
			vaneDrawMicroChevron(25.5, 15.2, YES, [fg colorWithAlphaComponent:0.48]);
			vaneDrawMicroChevron(25.5, 6.5, NO, [fg colorWithAlphaComponent:0.80]);

			drawSpeedRow(primaryStr, 11.4, upNumAttrs, upUnitAttrs);
			drawSpeedRow(secondaryStr, 1.8, downNumAttrs, downUnitAttrs);

			[rightPS release];
			[leftPS release];
		} else if (mode == 2) {
			CGFloat x = 24.0;
			// Share one exact typographic baseline vertically centered on rttFont's capHeight inside 22pt.
			const CGFloat rttY = round(((ptH - [rttFont capHeight]) * 0.5 + [rttFont descender]) * 2.0) * 0.5;
			const CGFloat baseline = rttY - [rttFont descender];
			if (hasRegion) {
				CGFloat regY = baseline + [regionFont descender];
				[primaryStr drawAtPoint:NSMakePoint(x, regY) withAttributes:regionAttrs];
				x += regionW + 4.0;
			}
			if (hasNumericRTT) {
				[secondaryStr drawAtPoint:NSMakePoint(x, rttY) withAttributes:rttAttrs];
				CGFloat unitY = baseline + [unitFont descender];
				[@"ms" drawAtPoint:NSMakePoint(x + rttW + 1.0, unitY) withAttributes:unitAttrs];
			} else {
				NSString *fallback = [secondaryStr length] > 0 ? secondaryStr : @"—";
				CGFloat fbY = baseline + [regionFont descender];
				[fallback drawAtPoint:NSMakePoint(x, fbY) withAttributes:regionAttrs];
			}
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

static NSStatusBarButton *vaneFindStatusBarButton(NSView *view) {
	if (!view) return nil;
	if ([view isKindOfClass:[NSStatusBarButton class]]) {
		return (NSStatusBarButton *)view;
	}
	for (NSView *sub in [view subviews]) {
		NSStatusBarButton *found = vaneFindStatusBarButton(sub);
		if (found) return found;
	}
	return nil;
}

// Wails v3's systemTraySetIcon forces [image setSize:NSMakeSize(thickness, thickness)] (square 22x22pt),
// squishing wide speed/latency menu bar canvases horizontally. Restore the true aspect-preserving point
// size right after Wails's main-queue dispatch so NSStatusBarButton expands cleanly to the rendered width.
static void vaneFixTrayButtonImageAspect(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		CGFloat thickness = [[NSStatusBar systemStatusBar] thickness];
		if (thickness <= 0) thickness = 22.0;
		for (NSWindow *win in [NSApp windows]) {
			NSStatusBarButton *btn = vaneFindStatusBarButton([win contentView]);
			if (!btn) continue;
			NSImage *img = btn.image;
			if (!img) continue;
			NSImageRep *rep = [[img representations] firstObject];
			if (!rep || rep.pixelsWide <= 0 || rep.pixelsHigh <= 0) continue;
			CGFloat ptW = round(thickness * ((CGFloat)rep.pixelsWide / (CGFloat)rep.pixelsHigh) * 2.0) * 0.5;
			NSSize target = NSMakeSize(ptW, thickness);
			if (!NSEqualSizes(img.size, target)) {
				NSImage *resized = [img copy];
				[resized setSize:target];
				for (NSImageRep *r in [resized representations]) {
					[r setSize:target];
				}
				btn.imageScaling = NSImageScaleNone;
				btn.image = resized;
				[resized release];
				[btn invalidateIntrinsicContentSize];
				[btn setNeedsDisplay:YES];
			}
		}
	});
}
*/
import "C"

import "unsafe"

type trayDisplayMode int

const (
	trayModeIcon trayDisplayMode = iota
	trayModeSpeed
	trayModeLatency
)

func renderMenuBarIconPNG(baseIconPNG []byte, sysProxyOn, tunOn bool, mode trayDisplayMode, primaryText, secondaryText string) (pngBytes []byte, isTemplate bool) {
	return renderMenuBarIconPNGWithAppearance(baseIconPNG, sysProxyOn, tunOn, mode, primaryText, secondaryText, -1)
}

func renderMenuBarIconPNGWithAppearance(baseIconPNG []byte, sysProxyOn, tunOn bool, mode trayDisplayMode, primaryText, secondaryText string, darkOverride int) ([]byte, bool) {
	cPrimary := C.CString(primaryText)
	cSecondary := C.CString(secondaryText)
	defer C.free(unsafe.Pointer(cPrimary))
	defer C.free(unsafe.Pointer(cSecondary))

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
		C.int(mode),
		cPrimary,
		cSecondary,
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

func fixMenuBarIconAspect() {
	C.vaneFixTrayButtonImageAspect()
}
