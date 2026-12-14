// Electron hands app-region: drag to AppKit. These clicks never reach the DOM.
// Keep the original mouse-down and drag tracking, replacing only the second
// mouse-up that would otherwise follow the system's zoom/minimize preference.
#import <AppKit/AppKit.h>
#include <node_api.h>

static BOOL draggable(NSWindow *window, NSPoint point) {
  if (window.styleMask & NSWindowStyleMaskFullScreen) return NO;
  NSView *view = window.contentView;
  NSRect frame = view.frame;
  // Exclude resize handles and the native traffic lights. Chromium's content
  // view returns nil on draggable backgrounds, a view on interactive content.
  if (!NSPointInRect(point, NSInsetRect(frame, 5, 5))) return NO;
  NSButton *green = [window standardWindowButton:NSWindowZoomButton];
  NSRect lights = [green convertRect:green.bounds toView:nil];
  if (point.x <= NSMaxX(lights) && point.y >= NSMinY(lights) - 5) return NO;
  return [view hitTest:point] == nil;
}

typedef struct {
  BOOL pressed;
  NSPoint start;
} Click;

static BOOL doubleClick(Click *click, NSWindow *win, NSEvent *event) {
  NSPoint p = event.locationInWindow;
  // Window coordinates stay almost constant when the window follows the mouse.
  NSPoint screen = [win convertPointToScreen:p];
  if (event.type == NSEventTypeLeftMouseDown) {
    click->start = screen;
    click->pressed = event.clickCount == 2 && !(event.modifierFlags & NSEventModifierFlagControl) &&
                     draggable(win, p);
  } else if (click->pressed && hypot(screen.x - click->start.x, screen.y - click->start.y) > 3) {
    click->pressed = NO;
  } else if (click->pressed && event.type == NSEventTypeLeftMouseUp) {
    click->pressed = NO;
    return event.clickCount == 2 && draggable(win, p);
  }
  return NO;
}

// Mu uses AppKit's default standard frame (the display work area).
// AppKit remembers the user frame independently for each window.
static BOOL handleClick(Click *click, NSWindow *window, NSEvent *event) {
  if (!doubleClick(click, window, event)) return NO;
  [window zoom:nil];
  return YES;
}

static void observe(NSWindow *window) {
  __weak NSWindow *target = window;
  __block Click click = {0};
  NSEventMask mask = NSEventMaskLeftMouseDown | NSEventMaskLeftMouseDragged | NSEventMaskLeftMouseUp;
  id monitor = [NSEvent addLocalMonitorForEventsMatchingMask:mask handler:^NSEvent *(NSEvent *event) {
    NSWindow *win = target;
    if (!win || event.window != win) return event;
    return handleClick(&click, win, event) ? nil : event;
  }];
  NSNotificationCenter *center = NSNotificationCenter.defaultCenter;
  __block id close = [center addObserverForName:NSWindowWillCloseNotification object:window queue:nil
      usingBlock:^(NSNotification *note) {
        [NSEvent removeMonitor:monitor];
        [NSNotificationCenter.defaultCenter removeObserver:close];
        close = nil;
      }];
}

// The packaged check can exercise the recognizer using local AppKit events
// without dispatching them to the desktop or switching Spaces.
static BOOL probe(NSWindow *window, NSPoint point, double drag, BOOL apply) {
  Click click = {0};
  NSEvent *(^mouse)(NSEventType, NSPoint) = ^NSEvent *(NSEventType type, NSPoint p) {
    return [NSEvent mouseEventWithType:type location:p modifierFlags:0 timestamp:0
                          windowNumber:window.windowNumber context:nil eventNumber:0 clickCount:2 pressure:1];
  };
  doubleClick(&click, window, mouse(NSEventTypeLeftMouseDown, point));
  if (drag) doubleClick(&click, window, mouse(NSEventTypeLeftMouseDragged, NSMakePoint(point.x + drag, point.y)));
  NSEvent *up = mouse(NSEventTypeLeftMouseUp, point);
  if (apply) return !window.visible && handleClick(&click, window, up);
  return doubleClick(&click, window, up);
}

static napi_value titlebar(napi_env env, napi_callback_info info) {
  size_t count = 5, size = 0;
  napi_value args[5], result;
  void *bytes;
  napi_get_cb_info(env, info, &count, args, NULL, NULL);
  if (!count || napi_get_buffer_info(env, args[0], &bytes, &size) != napi_ok || size != sizeof(void *)) {
    napi_throw_type_error(env, NULL, "Expected a native window handle");
    return NULL;
  }
  NSView *view = (__bridge NSView *)*(void **)bytes;
  NSWindow *window = view.window;
  if (count >= 3) {
    double x, y, drag = 0;
    bool apply = false;
    if (napi_get_value_double(env, args[1], &x) != napi_ok ||
        napi_get_value_double(env, args[2], &y) != napi_ok ||
        (count >= 4 && napi_get_value_double(env, args[3], &drag) != napi_ok) ||
        (count == 5 && napi_get_value_bool(env, args[4], &apply) != napi_ok)) {
      napi_throw_type_error(env, NULL, "Expected window coordinates");
      return NULL;
    }
    napi_get_boolean(env, probe(window, NSMakePoint(x, NSMaxY(window.contentView.frame) - y), drag, apply), &result);
  } else {
    observe(window);
    napi_get_undefined(env, &result);
  }
  return result;
}

NAPI_MODULE_INIT() {
  napi_value function;
  napi_create_function(env, "titlebar", NAPI_AUTO_LENGTH, titlebar, NULL, &function);
  return function;
}
