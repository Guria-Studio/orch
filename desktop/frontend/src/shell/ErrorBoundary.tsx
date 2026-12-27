import { Component, type ReactNode } from "react";
import { reportWindowError } from "../errorReport";

type Props = { fallback: (error: unknown, reset: () => void) => ReactNode; children: ReactNode; resetKey?: string };

// What a render below threw (a lazy chunk that failed to load, most often)
// shows as fallback(error, reset) instead of an empty pane; reset renders the
// children again, and so does a new resetKey while the fallback shows.
export class ErrorBoundary extends Component<Props, { error: unknown }> {
  state = { error: null as unknown };

  static getDerivedStateFromError(error: unknown) {
    return { error: error ?? new Error("unknown error") };
  }

  componentDidCatch(error: unknown) {
    console.warn("orch: a view failed to render", error);
    reportWindowError("render", error);
  }

  // Only when the fallback showed before this update: a new key whose own
  // children throw at once is not tried a second time.
  componentDidUpdate(prev: Props, before: { error: unknown }) {
    if (before.error && this.state.error && prev.resetKey !== this.props.resetKey) this.reset();
  }

  reset = () => this.setState({ error: null });

  render() {
    return this.state.error ? this.props.fallback(this.state.error, this.reset) : this.props.children;
  }
}
