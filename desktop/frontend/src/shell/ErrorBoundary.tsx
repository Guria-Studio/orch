import { Component, type ReactNode } from "react";

// What a render below threw (a lazy chunk that failed to load, most often)
// shows as fallback(error, reset) instead of an empty pane; reset renders the
// children again.
export class ErrorBoundary extends Component<{ fallback: (error: unknown, reset: () => void) => ReactNode; children: ReactNode }, { error: unknown }> {
  state = { error: null as unknown };

  static getDerivedStateFromError(error: unknown) {
    return { error: error ?? new Error("unknown error") };
  }

  componentDidCatch(error: unknown) {
    console.warn("orch: a view failed to render", error);
  }

  reset = () => this.setState({ error: null });

  render() {
    return this.state.error ? this.props.fallback(this.state.error, this.reset) : this.props.children;
  }
}
