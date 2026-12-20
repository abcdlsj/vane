import React from 'react'

interface State {
  error: Error | null
}

export class ErrorBoundary extends React.Component<{ children: React.ReactNode }, State> {
  state: State = { error: null }

  static getDerivedStateFromError(error: Error): State {
    return { error }
  }

  componentDidCatch(error: Error, info: React.ErrorInfo) {
    console.error('Vane UI crashed:', error, info.componentStack)
  }

  render() {
    if (!this.state.error) {
      return this.props.children
    }
    return (
      <div
        className="flex h-screen w-screen flex-col items-center justify-center p-6"
        style={{ background: 'var(--bg-canvas)', color: 'var(--fg)' }}
      >
        <div
          className="w-full max-w-sm rounded-xl border p-5 shadow-sm"
          style={{ background: 'var(--bg-surface)', borderColor: 'var(--line-strong)' }}
        >
          <div className="text-sm font-medium">Vane Console encountered a rendering error</div>
          <p
            className="mt-2 break-words font-mono text-xs"
            style={{ color: 'var(--fg-2)' }}
          >
            {this.state.error.message || 'Unexpected UI error'}
          </p>
          <button
            type="button"
            onClick={() => window.location.reload()}
            className="mt-4 rounded-lg px-3 py-1.5 text-xs font-medium transition-opacity hover:opacity-90"
            style={{ background: 'var(--core-bg)', color: 'var(--core-fg)' }}
          >
            Reload Console
          </button>
        </div>
      </div>
    )
  }
}
