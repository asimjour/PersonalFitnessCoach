import { BrowserRouter, Navigate, Route, Routes } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { AuthProvider, homePathForRole, useAuth } from "./auth/AuthProvider";
import { RequireRole } from "./auth/RequireRole";
import { SignInPage } from "./auth/SignInPage";
import { MemberPlaceholderScreen, MemberShell } from "./member/MemberShell";
import { CoachPlaceholderScreen, CoachShell } from "./coach/CoachShell";
import { AdminPage } from "./admin/AdminPage";

function RootRedirect() {
  const { isReady, isSignedIn, me, meLoading } = useAuth();
  if (!isReady || meLoading) {
    return (
      <main style={{ padding: "2rem", textAlign: "center" }} aria-busy="true">
        <p>Loading…</p>
      </main>
    );
  }
  if (!isSignedIn || !me) {
    return <Navigate to="/signin" replace />;
  }
  return <Navigate to={homePathForRole(me.actor.role)} replace />;
}

export function createAppQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: 15_000,
        refetchOnWindowFocus: false,
      },
    },
  });
}

export function AppRoutes() {
  return (
    <Routes>
      <Route path="/" element={<RootRedirect />} />
      <Route path="/signin" element={<SignInPage />} />

      <Route
        path="/app"
        element={
          <RequireRole role="client">
            <MemberShell />
          </RequireRole>
        }
      >
        <Route
          index
          element={
            <MemberPlaceholderScreen
              title="Today"
              description="Your upcoming sessions will appear here once your coach sets up your queue."
            />
          }
        />
        <Route
          path="history"
          element={
            <MemberPlaceholderScreen
              title="History"
              description="Completed and skipped workouts will appear here."
            />
          }
        />
        <Route
          path="videos"
          element={
            <MemberPlaceholderScreen
              title="Videos"
              description="Upload form-check clips and review your coach's feedback here."
            />
          }
        />
        <Route
          path="chat"
          element={
            <MemberPlaceholderScreen
              title="Chat"
              description="Messages with your coach and meeting requests will appear here."
            />
          }
        />
        <Route
          path="me"
          element={
            <MemberPlaceholderScreen
              title="Me"
              description="Manage your display name, unit preference, timezone, and coaching link here."
            />
          }
        />
      </Route>

      <Route
        path="/coach"
        element={
          <RequireRole role="coach">
            <CoachShell />
          </RequireRole>
        }
      >
        <Route
          index
          element={
            <CoachPlaceholderScreen
              title="Today"
              description="Your daily coaching briefing will appear here."
            />
          }
        />
        <Route
          path="clients"
          element={
            <CoachPlaceholderScreen
              title="Clients"
              description="Your active clients and supervised AI-coach clients will appear here."
            />
          }
        />
        <Route
          path="videos"
          element={
            <CoachPlaceholderScreen
              title="Videos"
              description="Client form-check threads waiting for review will appear here."
            />
          }
        />
        <Route
          path="drafts"
          element={
            <CoachPlaceholderScreen
              title="Drafts"
              description="Pending AI assistant drafts awaiting your approval will appear here."
            />
          }
        />
        <Route
          path="escalations"
          element={
            <CoachPlaceholderScreen
              title="Escalations"
              description="Open pain and supervision escalations will appear here."
            />
          }
        />
        <Route
          path="exercises"
          element={
            <CoachPlaceholderScreen
              title="Exercises"
              description="Browse shared exercises and manage your custom exercise library here."
            />
          }
        />
        <Route
          path="profile"
          element={
            <CoachPlaceholderScreen
              title="Profile"
              description="Edit your coaching bio, specialties, capacity, and preferences here."
            />
          }
        />
        <Route
          path="invitations"
          element={
            <CoachPlaceholderScreen
              title="Invitations"
              description="Create and track client invitation links here."
            />
          }
        />
      </Route>

      <Route
        path="/admin"
        element={
          <RequireRole role="admin">
            <AdminPage />
          </RequireRole>
        }
      />

      <Route path="*" element={<RootRedirect />} />
    </Routes>
  );
}

const defaultQueryClient = createAppQueryClient();

export function App() {
  return (
    <QueryClientProvider client={defaultQueryClient}>
      <BrowserRouter>
        <AuthProvider>
          <AppRoutes />
        </AuthProvider>
      </BrowserRouter>
    </QueryClientProvider>
  );
}
