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
static char vaneLastWebViewReloadKey;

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

static NSScreen *vanePreferredScreen(void) {
	NSArray<NSScreen *> *screens = [NSScreen screens];
	if (screens.count == 0) {
		return [NSScreen mainScreen];
	}
	NSPoint mouse = [NSEvent mouseLocation];
	for (NSScreen *screen in screens) {
		if (NSPointInRect(mouse, screen.frame)) {
			return screen;
		}
	}
	NSScreen *main = [NSScreen mainScreen];
	return main ? main : screens.firstObject;
}

static BOOL vaneWindowHasVisibleIntersection(NSWindow *window) {
	NSRect frame = [window frame];
	if (frame.size.width < 100.0 || frame.size.height < 80.0) {
		return NO;
	}
	for (NSScreen *screen in [NSScreen screens]) {
		NSRect inter = NSIntersectionRect(frame, screen.visibleFrame);
		if (inter.size.width >= 80.0 && inter.size.height >= 40.0) {
			return YES;
		}
	}
	return NO;
}

// Self-heals windows whose coordinates drifted off-screen after display sleep/disconnect
// or whose alpha was left dimmed by an interrupted hide/show transition.
static int vaneEnsureWindowOnScreen(NSWindow *window) {
	if (!window) {
		return 0;
	}
	int healed = 0;
	if ([window alphaValue] < 0.99) {
		[window setAlphaValue:1.0];
		healed = 1;
	}
	if (([window styleMask] & NSWindowStyleMaskFullScreen) != 0) {
		return healed;
	}
	if (vaneWindowHasVisibleIntersection(window)) {
		return healed;
	}
	NSScreen *target = vanePreferredScreen();
	if (!target) {
		return healed;
	}
	NSRect vis = target.visibleFrame;
	NSRect frame = [window frame];
	if (frame.size.width < 400.0) {
		frame.size.width = 1180.0;
	}
	if (frame.size.height < 300.0) {
		frame.size.height = 760.0;
	}
	if (frame.size.width > vis.size.width) {
		frame.size.width = vis.size.width;
	}
	if (frame.size.height > vis.size.height) {
		frame.size.height = vis.size.height;
	}
	frame.origin.x = floor(vis.origin.x + (vis.size.width - frame.size.width) / 2.0);
	frame.origin.y = floor(vis.origin.y + (vis.size.height - frame.size.height) / 2.0);
	[window setFrame:frame display:YES animate:NO];
	return 1;
}

// Forces SkyLight to detach a CGWindowID pinned to a stale Space after long uptime,
// sleep/wake, or Mission Control churn by briefly cycling CanJoinAllSpaces.
static int vaneRebindWindowToActiveSpaceIfNeeded(NSWindow *window) {
	if (!window || ([window styleMask] & NSWindowStyleMaskFullScreen) != 0) {
		return 0;
	}
	if ([window isOnActiveSpace]) {
		return 0;
	}
	NSWindowCollectionBehavior orig = [window collectionBehavior];
	NSWindowCollectionBehavior join = (orig & ~NSWindowCollectionBehaviorMoveToActiveSpace) | NSWindowCollectionBehaviorCanJoinAllSpaces;
	[window setCollectionBehavior:join];
	[window orderOut:nil];
	[window makeKeyAndOrderFront:nil];
	[window orderFrontRegardless];
	[window setCollectionBehavior:orig];
	return 1;
}

// Forces a repaint/relayout of the WKWebView and its host content view to recover
// from purged CALayer/IOSurface backing stores after sleep or display reconfiguration.
static int vaneRefreshWebViewBacking(NSWindow *window) {
	if (!window) {
		return 0;
	}
	WKWebView *webView = vaneFindWebView(window);
	if (!webView) {
		return 0;
	}
	[webView setNeedsLayout:YES];
	[webView setNeedsDisplay:YES];
	[[window contentView] setNeedsDisplay:YES];
	return 1;
}

static BOOL vaneCanAutoReloadWebView(WKWebView *webView) {
	if (!webView) {
		return NO;
	}
	NSTimeInterval now = [[NSDate date] timeIntervalSinceReferenceDate];
	NSNumber *last = objc_getAssociatedObject(webView, &vaneLastWebViewReloadKey);
	if (last && (now - [last doubleValue]) < 5.0) {
		return NO;
	}
	objc_setAssociatedObject(webView, &vaneLastWebViewReloadKey, @(now), OBJC_ASSOCIATION_RETAIN_NONATOMIC);
	return YES;
}

// Probes whether a visible WKWebView has lost its WebContent process or rendered DOM
// (e.g. blank white window after long idle/sleep) and reloads it at most once per 5s.
static int vaneHealBlankWebView(void *nsWindowPtr) {
	if (!nsWindowPtr || ![NSThread isMainThread]) {
		return 0;
	}
	@autoreleasepool {
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		vaneRefreshWebViewBacking(window);
		WKWebView *webView = vaneFindWebView(window);
		if (!webView || [webView isLoading]) {
			return 0;
		}
		NSURL *url = [webView URL];
		if (!url || [url.absoluteString length] == 0 || [url.absoluteString isEqualToString:@"about:blank"]) {
			if (vaneCanAutoReloadWebView(webView)) {
				[webView reload];
				return 1;
			}
			return 0;
		}
		WKWebView *retainedWebView = [webView retain];
		[retainedWebView evaluateJavaScript:@"(function(){var r=document.getElementById('root');return Boolean(r&&r.childElementCount>0);})()"
			completionHandler:^(id result, NSError *error) {
				BOOL mounted = (!error && [result isKindOfClass:[NSNumber class]] && [(NSNumber *)result boolValue]);
				if (!mounted && ![retainedWebView isLoading] && vaneCanAutoReloadWebView(retainedWebView)) {
					[retainedWebView reload];
				}
				[retainedWebView release];
			}];
		return 0;
	}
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
		int healed = vaneEnsureWindowOnScreen(window);
		vaneRefreshWebViewBacking(window);
		if (!healed && [window isVisible] && [NSApp isActive] && [window isKeyWindow] && [window isOnActiveSpace]) {
			return 0;
		}
		vaneActivateApp();
		[window orderFrontRegardless];
		[window makeKeyAndOrderFront:nil];
		vaneRebindWindowToActiveSpaceIfNeeded(window);
		vaneRefreshWebViewBacking(window);
		return 1;
	}
}

static int vaneActivateWindowIfVisible(void *nsWindowPtr) {
	if (!nsWindowPtr || ![NSThread isMainThread]) {
		return 0;
	}
	@autoreleasepool {
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		if (![window isVisible]) {
			return 0;
		}
		int healed = vaneEnsureWindowOnScreen(window);
		vaneRefreshWebViewBacking(window);
		if (!healed && [NSApp isActive] && [window isKeyWindow] && [window isOnActiveSpace]) {
			return 0;
		}
		vaneActivateApp();
		[window orderFrontRegardless];
		[window makeKeyAndOrderFront:nil];
		vaneRebindWindowToActiveSpaceIfNeeded(window);
		vaneRefreshWebViewBacking(window);
		return 1;
	}
}

static void vaneProbeOffscreenRecovery(int *healedOut, int *onScreenAfterOut, double *alphaAfterOut) {
	@autoreleasepool {
		NSWindow *w = [[NSWindow alloc]
			initWithContentRect:NSMakeRect(-20000, -20000, 1180, 760)
			styleMask:(NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable)
			backing:NSBackingStoreBuffered
			defer:NO];
		[w setAlphaValue:0.0];
		*healedOut = vaneEnsureWindowOnScreen(w);
		*onScreenAfterOut = vaneWindowHasVisibleIntersection(w) ? 1 : 0;
		*alphaAfterOut = (double)[w alphaValue];
		[w release];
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
	"log"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

var desktopProcessStartedAt = time.Now()

func healBlankWebView(nativeWindow unsafe.Pointer) bool {
	if nativeWindow == nil {
		return false
	}
	return C.vaneHealBlankWebView(nativeWindow) != 0
}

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
	var lastTermReload atomic.Int64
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
		if time.Since(desktopProcessStartedAt) > 2*time.Second {
			application.InvokeAsync(func() {
				healBlankWebView(window.NativeWindow())
			})
		}
	})
	// Automatically recover when macOS jetsams or terminates the WKWebView WebContent
	// subprocess after long idle/sleep; Wails v3 emits this event without reloading.
	window.OnWindowEvent(events.Mac.WebViewWebContentProcessDidTerminate, func(*application.WindowEvent) {
		now := time.Now().UnixMilli()
		prev := lastTermReload.Load()
		if prev != 0 && now-prev < 2000 {
			return
		}
		if !lastTermReload.CompareAndSwap(prev, now) {
			return
		}
		log.Printf("vane: WKWebView WebContent process terminated; reloading window")
		application.InvokeAsync(func() {
			window.Reload()
		})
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
				if time.Since(desktopProcessStartedAt) > 2*time.Second {
					healBlankWebView(window.NativeWindow())
				}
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

type offscreenRecoveryProbeResult struct {
	healed        bool
	onScreenAfter bool
	alphaAfter    float64
}

func probeOffscreenRecovery() offscreenRecoveryProbeResult {
	var healed, onScreen C.int
	var alpha C.double
	C.vaneProbeOffscreenRecovery(&healed, &onScreen, &alpha)
	return offscreenRecoveryProbeResult{
		healed:        healed != 0,
		onScreenAfter: onScreen != 0,
		alphaAfter:    float64(alpha),
	}
}
