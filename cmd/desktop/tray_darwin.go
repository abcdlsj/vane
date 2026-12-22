//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa

#import <Cocoa/Cocoa.h>
#import <stdlib.h>
#import <math.h>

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

static BOOL vaneAppearanceIsDark(NSAppearance *appearance) {
	if (!appearance) return NO;
	NSAppearanceName match = [appearance bestMatchFromAppearancesWithNames:@[
		NSAppearanceNameAqua,
		NSAppearanceNameDarkAqua,
		NSAppearanceNameVibrantLight,
		NSAppearanceNameVibrantDark,
	]];
	return [match isEqualToString:NSAppearanceNameDarkAqua] ||
		[match isEqualToString:NSAppearanceNameVibrantDark];
}

// Inspects the live NSStatusBarButton's effectiveAppearance (which tracks the
// actual menu bar background — including black fullscreen menu bars and dark
// wallpapers even while system appearance is Light Mode), falling back to NSApp.
static BOOL vaneIsDarkAppearance(int darkOverride) {
	if (darkOverride == 1) return YES;
	if (darkOverride == 0) return NO;

	__block BOOL hasButtonAppearance = NO;
	__block BOOL buttonIsDark = NO;
	void (^queryButton)(void) = ^{
		if (!NSApp) return;
		for (NSWindow *win in [NSApp windows]) {
			NSStatusBarButton *btn = vaneFindStatusBarButton([win contentView]);
			if (!btn) continue;
			NSAppearance *app = [btn effectiveAppearance];
			if (app) {
				hasButtonAppearance = YES;
				buttonIsDark = vaneAppearanceIsDark(app);
				return;
			}
		}
	};
	if ([NSThread isMainThread]) {
		queryButton();
	} else if (NSApp) {
		dispatch_sync(dispatch_get_main_queue(), queryButton);
	}
	if (hasButtonAppearance) {
		return buttonIsDark;
	}
	if (NSApp) {
		return vaneAppearanceIsDark([NSApp effectiveAppearance]);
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
	const CGFloat halfW = 1.85;
	const CGFloat halfH = 1.05;
	if (up) {
		[chev moveToPoint:NSMakePoint(cx - halfW, cy - halfH)];
		[chev lineToPoint:NSMakePoint(cx, cy + halfH)];
		[chev lineToPoint:NSMakePoint(cx + halfW, cy - halfH)];
	} else {
		[chev moveToPoint:NSMakePoint(cx - halfW, cy + halfH)];
		[chev lineToPoint:NSMakePoint(cx, cy - halfH)];
		[chev lineToPoint:NSMakePoint(cx + halfW, cy + halfH)];
	}
	[chev setLineWidth:1.0];
	[chev setLineCapStyle:NSLineCapStyleRound];
	[chev setLineJoinStyle:NSLineJoinStyleRound];
	[color setStroke];
	[chev stroke];
}

static void vaneSplitSpeedToken(NSString *str, NSString **numOut, NSString **unitOut) {
	NSString *numPart = str ?: @"";
	NSString *unitPart = @"";
	if ([numPart length] >= 2) {
		unichar last = [numPart characterAtIndex:[numPart length] - 1];
		if (last == 'B' || last == 'K' || last == 'M' || last == 'G') {
			unitPart = [numPart substringFromIndex:[numPart length] - 1];
			numPart = [numPart substringToIndex:[numPart length] - 1];
		}
	}
	if (numOut) *numOut = numPart;
	if (unitOut) *unitOut = unitPart;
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

		// Prepare typography & measure dynamic width for speed / latency modes before creating canvas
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

		NSFont *speedNumFont = nil;
		NSFont *speedUnitFont = nil;
		NSDictionary *upNumAttrs = nil;
		NSDictionary *upUnitAttrs = nil;
		NSDictionary *downNumAttrs = nil;
		NSDictionary *downUnitAttrs = nil;
		NSString *upNum = @"";
		NSString *upUnit = @"";
		NSString *downNum = @"";
		NSString *downUnit = @"";
		CGFloat speedNumSlotW = 0.0;
		CGFloat speedUnitSlotW = 0.0;
		const CGFloat speedChevX = 23.0;
		const CGFloat speedNumX = 27.5;
		const CGFloat speedUnitGap = 0.8;

		const CGFloat ptH = 22.0;
		CGFloat ptW = 20.0;

		if (mode == 1) {
			speedNumFont = [NSFont monospacedDigitSystemFontOfSize:8.5 weight:NSFontWeightMedium];
			speedUnitFont = [NSFont systemFontOfSize:7.5 weight:NSFontWeightMedium];

			upNumAttrs = @{
				NSFontAttributeName: speedNumFont,
				NSForegroundColorAttributeName: [fg colorWithAlphaComponent:0.76],
			};
			upUnitAttrs = @{
				NSFontAttributeName: speedUnitFont,
				NSForegroundColorAttributeName: [fg colorWithAlphaComponent:0.62],
			};
			downNumAttrs = @{
				NSFontAttributeName: speedNumFont,
				NSForegroundColorAttributeName: [fg colorWithAlphaComponent:0.96],
			};
			downUnitAttrs = @{
				NSFontAttributeName: speedUnitFont,
				NSForegroundColorAttributeName: [fg colorWithAlphaComponent:0.78],
			};

			vaneSplitSpeedToken(primaryStr, &upNum, &upUnit);
			vaneSplitSpeedToken(secondaryStr, &downNum, &downUnit);

			// Reserve slots for the widest token fmtCompactRate can emit ("888"/"88.8" + widest
			// unit) so the canvas, and therefore the status item, keeps a constant width. A
			// width that jumps with traffic makes macOS re-layout the menu bar every tick and,
			// on crowded notched displays, hide the item whenever it no longer fits.
			CGFloat upNumW = ceil([upNum sizeWithAttributes:upNumAttrs].width);
			CGFloat downNumW = ceil([downNum sizeWithAttributes:downNumAttrs].width);
			CGFloat numRefW = fmax(ceil([@"888" sizeWithAttributes:downNumAttrs].width),
			                       ceil([@"88.8" sizeWithAttributes:downNumAttrs].width));
			speedNumSlotW = fmax(numRefW, fmax(upNumW, downNumW));

			CGFloat upUnitW = [upUnit length] > 0 ? ceil([upUnit sizeWithAttributes:upUnitAttrs].width) : 0.0;
			CGFloat downUnitW = [downUnit length] > 0 ? ceil([downUnit sizeWithAttributes:downUnitAttrs].width) : 0.0;
			CGFloat unitRefW = 0.0;
			for (NSString *u in @[ @"B", @"K", @"M", @"G" ]) {
				unitRefW = fmax(unitRefW, ceil([u sizeWithAttributes:downUnitAttrs].width));
			}
			speedUnitSlotW = fmax(unitRefW, fmax(upUnitW, downUnitW));

			CGFloat rightEdge = speedNumX + speedNumSlotW;
			if (speedUnitSlotW > 0.0) {
				rightEdge += speedUnitGap + speedUnitSlotW;
			}
			ptW = ceil(rightEdge + 1.5);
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
			// Stack two rows symmetrically around y=11.0 (total optical span ~14.6pt, matching the fin & native macOS icons),
			// aligning chevrons to exact cap-height midlines and units to exact text baselines.
			const CGFloat capH = [speedNumFont capHeight];
			const CGFloat rowGap = 2.4;
			const CGFloat topBaseline = round((ptH * 0.5 + rowGap * 0.5) * 2.0) * 0.5;
			const CGFloat botBaseline = round((ptH * 0.5 - rowGap * 0.5 - capH) * 2.0) * 0.5;

			const CGFloat topMidY = topBaseline + capH * 0.5;
			const CGFloat botMidY = botBaseline + capH * 0.5;

			vaneDrawMicroChevron(speedChevX, topMidY, YES, [fg colorWithAlphaComponent:0.60]);
			vaneDrawMicroChevron(speedChevX, botMidY, NO, [fg colorWithAlphaComponent:0.84]);

			void (^drawSpeedRow)(NSString *, NSString *, CGFloat, NSDictionary *, NSDictionary *) = ^(NSString *nStr, NSString *uStr, CGFloat baseline, NSDictionary *nAttrs, NSDictionary *uAttrs) {
				CGFloat nW = ceil([nStr sizeWithAttributes:nAttrs].width);
				CGFloat nX = speedNumX + (speedNumSlotW - nW);
				[nStr drawAtPoint:NSMakePoint(nX, baseline + [speedNumFont descender]) withAttributes:nAttrs];
				if ([uStr length] > 0) {
					CGFloat uX = speedNumX + speedNumSlotW + speedUnitGap;
					[uStr drawAtPoint:NSMakePoint(uX, baseline + [speedUnitFont descender]) withAttributes:uAttrs];
				}
			};

			drawSpeedRow(upNum, upUnit, topBaseline, upNumAttrs, upUnitAttrs);
			drawSpeedRow(downNum, downUnit, botBaseline, downNumAttrs, downUnitAttrs);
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

// Wails v3's systemTraySetIcon forces [image setSize:NSMakeSize(thickness, thickness)] (square 22x22pt),
// squishing wide speed/latency menu bar canvases horizontally, AND Wails v3's macosSystemTray.setIcon
// never clears s.isTemplateIcon after an earlier SetTemplateIcon call — leaving colored TUN/Proxy
// icons stuck as monochrome templates. Restore both the true aspect-preserving point size and the
// requested template flag right after Wails's main-queue dispatch.
static void vaneFixTrayButtonImageAspect(int isTemplate) {
	dispatch_async(dispatch_get_main_queue(), ^{
		CGFloat thickness = [[NSStatusBar systemStatusBar] thickness];
		if (thickness <= 0) thickness = 22.0;
		BOOL wantTemplate = (isTemplate != 0);
		for (NSWindow *win in [NSApp windows]) {
			NSStatusBarButton *btn = vaneFindStatusBarButton([win contentView]);
			if (!btn) continue;
			NSImage *img = btn.image;
			if (!img) continue;
			NSImageRep *rep = [[img representations] firstObject];
			if (!rep || rep.pixelsWide <= 0 || rep.pixelsHigh <= 0) continue;
			CGFloat ptW = round(thickness * ((CGFloat)rep.pixelsWide / (CGFloat)rep.pixelsHigh) * 2.0) * 0.5;
			NSSize target = NSMakeSize(ptW, thickness);
			if (!NSEqualSizes(img.size, target) || [img isTemplate] != wantTemplate) {
				NSImage *resized = [img copy];
				[resized setSize:target];
				[resized setTemplate:wantTemplate];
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

func fixMenuBarIconAspect(isTemplate bool) {
	v := C.int(0)
	if isTemplate {
		v = 1
	}
	C.vaneFixTrayButtonImageAspect(v)
}
