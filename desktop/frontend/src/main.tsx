import React from 'react';
import { createRoot } from 'react-dom/client';
import './styles.css';
import { App } from './App';

class ErrorBoundary extends React.Component<
  { children: React.ReactNode },
  { error: Error | null }
> {
  state: { error: Error | null } = { error: null };

  static getDerivedStateFromError(error: Error) {
    return { error };
  }

  render() {
    if (this.state.error) {
      return (
        <div
          style={{
            height: '100vh',
            display: 'flex',
            flexDirection: 'column',
            alignItems: 'center',
            justifyContent: 'center',
            gap: 12,
            padding: 24,
            background: '#131314',
            color: '#e3e3e3',
            textAlign: 'center',
          }}
        >
          <h2 style={{ margin: 0, fontSize: 18, fontWeight: 500 }}>Something went wrong</h2>
          <p style={{ margin: 0, maxWidth: 480, color: '#c4c7c5', fontSize: 13 }}>
            {this.state.error.message}
          </p>
          <button
            className="cmd-btn primary"
            onClick={() => {
              this.setState({ error: null });
              window.location.reload();
            }}
          >
            Reload CleanWin Explorer
          </button>
        </div>
      );
    }
    return this.props.children;
  }
}

createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <ErrorBoundary>
      <App />
    </ErrorBoundary>
  </React.StrictMode>
);
