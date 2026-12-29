package idclient

import (
	"fmt"
	"html"
)

// RenderLoopbackHTML returns the minimalist monochrome OAuth callback page
// matching Kip's clean text-only aesthetic (no icons or green status dots).
func RenderLoopbackHTML(appName, errMsg string) string {
	name := appName
	if name == "" {
		name = "App"
	}
	title := html.EscapeString(name + " — Signed in")
	heading := html.EscapeString("Signed in to " + name)
	body := "You can close this tab and return to the app."
	if errMsg != "" {
		title = html.EscapeString(name + " — Sign-in failed")
		heading = "Sign-in did not complete"
		body = html.EscapeString(errMsg) + " Return to the app to try again."
	}

	return fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <title>%s</title>
  <style>
    * { box-sizing: border-box; }
    body {
      margin: 0;
      min-height: 100vh;
      display: grid;
      place-items: center;
      background: #fafafa;
      color: #09090b;
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", system-ui, sans-serif;
    }
    @media (prefers-color-scheme: dark) {
      body { background: #09090b; color: #fafafa; }
      .card { background: #18181b; border-color: #27272a; }
      p { color: #a1a1aa; }
    }
    .card {
      width: min(360px, 90vw);
      padding: 28px 24px;
      border-radius: 14px;
      border: 1px solid #e4e4e7;
      background: #ffffff;
      text-align: center;
    }
    h1 { margin: 0 0 8px; font-size: 16px; font-weight: 600; letter-spacing: -0.01em; }
    p { margin: 0; font-size: 13px; color: #71717a; line-height: 1.5; }
  </style>
</head>
<body>
  <div class="card">
    <h1>%s</h1>
    <p>%s</p>
  </div>
</body>
</html>`, title, heading, body)
}
