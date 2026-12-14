//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <objc/message.h>
#import <objc/runtime.h>

static WKWebView *vaneFindWebViewInView(NSView *view) {
	if (!view) {
		return nil;
	}
	if ([view isKindOfClass:[WKWebView class]]) {
		return (WKWebView *)view;
	}
	for (NSView *sub in [view subviews]) {
		WKWebView *found = vaneFindWebViewInView(sub);
		if (found) {
			return found;
		}
	}
	return nil;
}

static WKWebView *vaneFindWebView(NSWindow *window) {
	if (!window) {
		return nil;
	}
	SEL webViewSel = NSSelectorFromString(@"webView");
	if ([window respondsToSelector:webViewSel]) {
		id candidate = ((id (*)(id, SEL))objc_msgSend)(window, webViewSel);
		if ([candidate isKindOfClass:[WKWebView class]]) {
			return (WKWebView *)candidate;
		}
	}
	return vaneFindWebViewInView([window contentView]);
}

// Disables WebKit's default 60fps cap on ProMotion displays so scrolling and
// interactive topology hover run at native 120Hz.
static int vaneDisable60FPSCapOnPreferences(WKPreferences *prefs) {
	if (!prefs) {
		return 0;
	}
	NSString *targetKey = @"PreferPageRenderingUpdatesNear60FPSEnabled";
	SEL keySel = NSSelectorFromString(@"key");

	struct {
		NSString *listSelName;
		NSString *setSelName;
	} variants[2] = {
		{ @"_features", @"_setEnabled:forFeature:" },
		{ @"_experimentalFeatures", @"_setEnabled:forExperimentalFeature:" },
	};

	Class prefsClass = [WKPreferences class];
	for (int i = 0; i < 2; i++) {
		SEL listSel = NSSelectorFromString(variants[i].listSelName);
		SEL setSel = NSSelectorFromString(variants[i].setSelName);
		if (![prefsClass respondsToSelector:listSel] || ![prefs respondsToSelector:setSel]) {
			continue;
		}
		NSArray *features = ((id (*)(id, SEL))objc_msgSend)(prefsClass, listSel);
		if (![features isKindOfClass:[NSArray class]]) {
			continue;
		}
		for (id feature in features) {
			if (![feature respondsToSelector:keySel]) {
				continue;
			}
			id key = ((id (*)(id, SEL))objc_msgSend)(feature, keySel);
			if ([key isKindOfClass:[NSString class]] && [(NSString *)key isEqualToString:targetKey]) {
				((void (*)(id, SEL, BOOL, id))objc_msgSend)(prefs, setSel, NO, feature);
				return 1;
			}
		}
	}
	return 0;
}

// Disable browser swipe navigation, pinch zoom, and rubber-band overscroll on the desktop shell.
static int vaneDisableWebViewOverscroll(WKWebView *webView) {
	if (!webView) {
		return 0;
	}
	webView.allowsBackForwardNavigationGestures = NO;
	webView.allowsMagnification = NO;

	int applied = 0;
	NSString *selectors[3] = {
		@"_setRubberBandingEnabled:",
		@"_setAlwaysBounceVertical:",
		@"_setAlwaysBounceHorizontal:",
	};
	for (int i = 0; i < 3; i++) {
		SEL sel = NSSelectorFromString(selectors[i]);
		if ([webView respondsToSelector:sel]) {
			((void (*)(id, SEL, BOOL))objc_msgSend)(webView, sel, NO);
			applied++;
		}
	}
	return applied;
}

static const CGFloat vaneHeaderHeight = 42.0;
static const CGFloat vaneTrafficLightLeft = 14.0;

// Aligns native macOS traffic lights cleanly inside Vane's 42pt top drag strip without
// attaching an NSToolbar (keeping compact native 16pt corners on macOS 26+).
static int vaneAlignTrafficLights(NSWindow *window, CGFloat headerHeight, CGFloat leftInset) {
	if (!window) {
		return 0;
	}
	if (([window styleMask] & NSWindowStyleMaskFullScreen) != 0) {
		return 0;
	}
	NSButton *closeBtn = [window standardWindowButton:NSWindowCloseButton];
	NSButton *miniBtn = [window standardWindowButton:NSWindowMiniaturizeButton];
	NSButton *zoomBtn = [window standardWindowButton:NSWindowZoomButton];
	if (!closeBtn || !miniBtn || !zoomBtn) {
		return 0;
	}
	NSView *titlebarView = [closeBtn superview];
	NSView *container = [titlebarView superview];
	NSView *themeFrame = [container superview];
	if (!titlebarView || !container || !themeFrame) {
		return 0;
	}

	NSRect cFrame = [container frame];
	NSRect tfBounds = [themeFrame bounds];
	NSRect closeFrame = [closeBtn frame];
	if (cFrame.size.height <= 0 || closeFrame.size.height <= 0) {
		return 0;
	}

	CGFloat targetH = headerHeight;
	CGFloat targetOriginY = tfBounds.size.height - targetH;
	if (fabs(cFrame.origin.y - targetOriginY) > 0.5 || fabs(cFrame.size.height - targetH) > 0.5) {
		cFrame.origin.y = targetOriginY;
		cFrame.size.height = targetH;
		[container setFrame:cFrame];
	}

	NSRect tbBounds = [titlebarView bounds];
	CGFloat topInset = floor((headerHeight - closeFrame.size.height) / 2.0 + 0.5);
	CGFloat targetY = round(tbBounds.size.height - topInset - closeFrame.size.height);
	CGFloat pitch = [miniBtn frame].origin.x - closeFrame.origin.x;
	if (pitch <= 0) {
		pitch = 20.0;
	}
	NSButton *buttons[3] = { closeBtn, miniBtn, zoomBtn };
	for (int i = 0; i < 3; i++) {
		NSRect bf = [buttons[i] frame];
		CGFloat targetX = leftInset + pitch * i;
		if (fabs(bf.origin.x - targetX) > 0.5 || fabs(bf.origin.y - targetY) > 0.5) {
			bf.origin.x = targetX;
			bf.origin.y = targetY;
			[buttons[i] setFrame:bf];
		}
	}
	return 1;
}

@interface VaneTrafficLightKeeper : NSObject {
	NSWindow *_window;
	BOOL _applying;
}
- (instancetype)initWithWindow:(NSWindow *)window;
@end

@implementation VaneTrafficLightKeeper
- (instancetype)initWithWindow:(NSWindow *)window {
	self = [super init];
	if (self) {
		_window = window;
		NSNotificationCenter *nc = [NSNotificationCenter defaultCenter];
		NSArray<NSNotificationName> *names = @[
			NSWindowDidResizeNotification,
			NSWindowDidEndLiveResizeNotification,
			NSWindowDidBecomeKeyNotification,
			NSWindowDidResignKeyNotification,
			NSWindowDidExitFullScreenNotification,
			NSWindowDidDeminiaturizeNotification,
		];
		for (NSNotificationName name in names) {
			[nc addObserver:self selector:@selector(realign:) name:name object:window];
		}
		NSView *container = [[[window standardWindowButton:NSWindowCloseButton] superview] superview];
		if (container) {
			[container setPostsFrameChangedNotifications:YES];
			[nc addObserver:self selector:@selector(realign:) name:NSViewFrameDidChangeNotification object:container];
		}
		[self realign:nil];
	}
	return self;
}

- (void)dealloc {
	[[NSNotificationCenter defaultCenter] removeObserver:self];
	[super dealloc];
}

- (void)realign:(NSNotification *)note {
	(void)note;
	if (_applying) {
		return;
	}
	NSWindow *win = _window;
	if (!win) {
		return;
	}
	_applying = YES;
	vaneAlignTrafficLights(win, vaneHeaderHeight, vaneTrafficLightLeft);
	_applying = NO;
}
@end

static char vaneTrafficLightKeeperKey;

static int vaneInstallTrafficLightKeeper(NSWindow *window) {
	if (!window) {
		return 0;
	}
	VaneTrafficLightKeeper *existing = objc_getAssociatedObject(window, &vaneTrafficLightKeeperKey);
	if (existing) {
		return 1;
	}
	VaneTrafficLightKeeper *keeper = [[VaneTrafficLightKeeper alloc] initWithWindow:window];
	objc_setAssociatedObject(window, &vaneTrafficLightKeeperKey, keeper, OBJC_ASSOCIATION_RETAIN_NONATOMIC);
	[keeper release];
	return 1;
}

static int vaneConfigureNativeWindowWebView(void *nsWindowPtr, int *refreshUnlockedOut, int *overscrollAppliedOut) {
	if (refreshUnlockedOut) *refreshUnlockedOut = 0;
	if (overscrollAppliedOut) *overscrollAppliedOut = 0;
	if (!nsWindowPtr || ![NSThread isMainThread]) {
		return 0;
	}
	@autoreleasepool {
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		vaneInstallTrafficLightKeeper(window);
		WKWebView *webView = vaneFindWebView(window);
		if (!webView) {
			return 0;
		}
		int unlocked = vaneDisable60FPSCapOnPreferences(webView.configuration.preferences);
		int overscroll = vaneDisableWebViewOverscroll(webView);
		if (refreshUnlockedOut) *refreshUnlockedOut = unlocked;
		if (overscrollAppliedOut) *overscrollAppliedOut = overscroll;
		return 1;
	}
}

static void vaneActivateApp(void) {
	if ([NSApp isHidden]) {
		[NSApp unhide:nil];
	}
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
	[[NSRunningApplication currentApplication] activateWithOptions:NSApplicationActivateIgnoringOtherApps];
	[NSApp activateIgnoringOtherApps:YES];
#pragma clang diagnostic pop
}

static int vaneActivateWindow(void *nsWindowPtr) {
	if (!nsWindowPtr || ![NSThread isMainThread]) {
		return 0;
	}
	@autoreleasepool {
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		vaneInstallTrafficLightKeeper(window);
		if ([window isMiniaturized]) {
			[window deminiaturize:nil];
		}
		if ([window isVisible] && [NSApp isActive] && [window isKeyWindow] && [window isOnActiveSpace]) {
			return 0;
		}
		vaneActivateApp();
		[window orderFrontRegardless];
		[window makeKeyAndOrderFront:nil];
		return 1;
	}
}

static int vaneActivateWindowIfVisible(void *nsWindowPtr) {
	if (!nsWindowPtr || ![NSThread isMainThread]) {
		return 0;
	}
	@autoreleasepool {
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		if (![window isVisible] || ([NSApp isActive] && [window isKeyWindow] && [window isOnActiveSpace])) {
			return 0;
		}
		vaneActivateApp();
		[window orderFrontRegardless];
		[window makeKeyAndOrderFront:nil];
		return 1;
	}
}

static void vaneProbeTrafficLightAlignment(
	double *centerYOut,
	double *leftOut,
	double *containerTopGapOut,
	double *afterResizeCenterYOut,
	int *alignedOut
) {
	@autoreleasepool {
		NSWindow *w = [[NSWindow alloc]
			initWithContentRect:NSMakeRect(0, 0, 1180, 760)
			styleMask:(NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable | NSWindowStyleMaskFullSizeContentView)
			backing:NSBackingStoreBuffered
			defer:NO];
		w.titlebarAppearsTransparent = YES;
		w.titleVisibility = NSWindowTitleHidden;
		[w layoutIfNeeded];
		*alignedOut = vaneInstallTrafficLightKeeper(w);
		NSButton *closeBtn = [w standardWindowButton:NSWindowCloseButton];
		NSView *container = [[closeBtn superview] superview];
		NSView *themeFrame = [container superview];
		NSRect cFrame = [container frame];
		NSRect tfBounds = [themeFrame bounds];
		*containerTopGapOut = (double)(tfBounds.size.height - (cFrame.origin.y + cFrame.size.height));
		NSRect btnInWin = [closeBtn convertRect:[closeBtn bounds] toView:nil];
		*centerYOut = (double)(w.frame.size.height - (btnInWin.origin.y + btnInWin.size.height / 2.0));
		*leftOut = (double)btnInWin.origin.x;

		[w setFrame:NSMakeRect(0, 0, 980, 660) display:NO];
		[w layoutIfNeeded];
		NSRect afterWin = [closeBtn convertRect:[closeBtn bounds] toView:nil];
		*afterResizeCenterYOut = (double)(w.frame.size.height - (afterWin.origin.y + afterWin.size.height / 2.0));
		[w release];
	}
}
*/
import "C"

import (
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func configureNativeWindowWebView(nativeWindow unsafe.Pointer) (found, refreshUnlocked bool, overscrollApplied int) {
	if nativeWindow == nil {
		return false, false, 0
	}
	var unlocked, overscroll C.int
	ok := C.vaneConfigureNativeWindowWebView(nativeWindow, &unlocked, &overscroll)
	return ok != 0, unlocked != 0, int(overscroll)
}

func activateNativeWindow(nativeWindow unsafe.Pointer) bool {
	if nativeWindow == nil {
		return false
	}
	return C.vaneActivateWindow(nativeWindow) != 0
}

func activateNativeWindowIfVisible(nativeWindow unsafe.Pointer) bool {
	if nativeWindow == nil {
		return false
	}
	return C.vaneActivateWindowIfVisible(nativeWindow) != 0
}

func attachNativeWebViewConfig(app *application.App, window *application.WebviewWindow) func() {
	var done atomic.Bool
	applyNow := func() {
		if done.Load() || window == nil {
			return
		}
		found, _, _ := configureNativeWindowWebView(window.NativeWindow())
		if found {
			done.Store(true)
		}
	}
	tryConfigure := func() {
		if done.Load() {
			return
		}
		application.InvokeAsync(applyNow)
	}
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		tryConfigure()
	})
	window.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
		tryConfigure()
	})
	return applyNow
}

var windowActivateGen atomic.Uint64

func showAndActivateWindow(window *application.WebviewWindow, ensureConfigured func(), followUpDelay time.Duration) {
	if window == nil {
		return
	}
	gen := windowActivateGen.Add(1)
	application.InvokeAsync(func() {
		if ensureConfigured != nil {
			ensureConfigured()
		}
		window.UnMinimise()
		window.Show()
		activateNativeWindow(window.NativeWindow())
	})
	if followUpDelay > 0 {
		time.AfterFunc(followUpDelay, func() {
			if windowActivateGen.Load() != gen {
				return
			}
			application.InvokeAsync(func() {
				if windowActivateGen.Load() != gen {
					return
				}
				activateNativeWindowIfVisible(window.NativeWindow())
			})
		})
	}
}

type trafficLightProbeResult struct {
	centerY            float64
	left               float64
	containerTopGap    float64
	afterResizeCenterY float64
	aligned            bool
}

func probeTrafficLightAlignment() trafficLightProbeResult {
	var cy, l, g, rcy C.double
	var ok C.int
	C.vaneProbeTrafficLightAlignment(&cy, &l, &g, &rcy, &ok)
	return trafficLightProbeResult{
		centerY:            float64(cy),
		left:               float64(l),
		containerTopGap:    float64(g),
		afterResizeCenterY: float64(rcy),
		aligned:            ok != 0,
	}
}
