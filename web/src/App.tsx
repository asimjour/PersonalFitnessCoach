import { BrowserRouter, Navigate, Route, Routes } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { AuthProvider, homePathForRole, useAuth } from "./auth/AuthProvider";
import { RequireRole } from "./auth/RequireRole";
import { SignInPage } from "./auth/SignInPage";
import { CheckInPage } from "./member/CheckInPage";
import { ChooseCoachPage } from "./member/ChooseCoachPage";
import { InvitePage } from "./member/InvitePage";
import { MePage } from "./member/MePage";
import { MemberHistoryPage } from "./member/MemberHistoryPage";
import { MemberProgressPage } from "./member/MemberProgressPage";
import { MemberSessionPage } from "./member/MemberSessionPage";
import { MemberPlaceholderScreen, MemberShell } from "./member/MemberShell";
import { MemberTodayPage } from "./member/MemberTodayPage";
import { MemberVideosPage } from "./member/MemberVideosPage";
import { MemberVideoThreadPage } from "./member/MemberVideoThreadPage";
import { NewVideoPage } from "./member/NewVideoPage";
import { WorkoutLoggerPage } from "./member/WorkoutLoggerPage";
import { CoachClientDetailPage } from "./coach/CoachClientDetailPage";
import { CoachClientsPage } from "./coach/CoachClientsPage";
import { CoachExercisesPage } from "./coach/CoachExercisesPage";
import { CoachInvitationsPage } from "./coach/CoachInvitationsPage";
import { CoachProfilePage } from "./coach/CoachProfilePage";
import { CoachPlaceholderScreen, CoachShell } from "./coach/CoachShell";
import { CoachVideoReviewPage } from "./coach/CoachVideoReviewPage";
import { CoachVideosPage } from "./coach/CoachVideosPage";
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
      <Route path="/invite/:token" element={<InvitePage />} />

      <Route
        path="/app"
        element={
          <RequireRole role="client">
            <MemberShell />
          </RequireRole>
        }
      >
        <Route index element={<MemberTodayPage />} />
        <Route path="coaches" element={<ChooseCoachPage />} />
        <Route path="sessions/:sessionId" element={<MemberSessionPage />} />
        <Route path="sessions/:sessionId/log" element={<WorkoutLoggerPage />} />
        <Route path="check-in/:logId" element={<CheckInPage />} />
        <Route path="history" element={<MemberHistoryPage />} />
        <Route path="progress" element={<MemberProgressPage />} />
        <Route path="videos" element={<MemberVideosPage />} />
        <Route path="videos/new" element={<NewVideoPage />} />
        <Route path="videos/:threadId" element={<MemberVideoThreadPage />} />
        <Route
          path="chat"
          element={
            <MemberPlaceholderScreen
              title="Chat"
              description="Messages with your coach and meeting requests will appear here."
            />
          }
        />
        <Route path="me" element={<MePage />} />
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
        <Route path="clients" element={<CoachClientsPage />} />
        <Route path="clients/:linkId" element={<CoachClientDetailPage />} />
        <Route path="videos" element={<CoachVideosPage />} />
        <Route path="videos/:threadId" element={<CoachVideoReviewPage />} />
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
        <Route path="exercises" element={<CoachExercisesPage />} />
        <Route path="profile" element={<CoachProfilePage />} />
        <Route path="invitations" element={<CoachInvitationsPage />} />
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
