import { lazy, Suspense } from "react";
import { BrowserRouter, Navigate, Route, Routes } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { AuthProvider, homePathForRole, useAuth } from "./auth/AuthProvider";
import { RequireRole } from "./auth/RequireRole";

const SignInPage = lazy(() => import("./auth/SignInPage").then((m) => ({ default: m.SignInPage })));
const InvitePage = lazy(() =>
  import("./member/InvitePage").then((m) => ({ default: m.InvitePage })),
);
const MemberShell = lazy(() =>
  import("./member/MemberShell").then((m) => ({ default: m.MemberShell })),
);
const MemberTodayPage = lazy(() =>
  import("./member/MemberTodayPage").then((m) => ({ default: m.MemberTodayPage })),
);
const ChooseCoachPage = lazy(() =>
  import("./member/ChooseCoachPage").then((m) => ({ default: m.ChooseCoachPage })),
);
const MemberCoachProfilePage = lazy(() =>
  import("./member/MemberCoachProfilePage").then((m) => ({ default: m.MemberCoachProfilePage })),
);
const MemberSessionPage = lazy(() =>
  import("./member/MemberSessionPage").then((m) => ({ default: m.MemberSessionPage })),
);
const WorkoutLoggerPage = lazy(() =>
  import("./member/WorkoutLoggerPage").then((m) => ({ default: m.WorkoutLoggerPage })),
);
const CheckInPage = lazy(() =>
  import("./member/CheckInPage").then((m) => ({ default: m.CheckInPage })),
);
const MemberHistoryPage = lazy(() =>
  import("./member/MemberHistoryPage").then((m) => ({ default: m.MemberHistoryPage })),
);
const MemberProgressPage = lazy(() =>
  import("./member/MemberProgressPage").then((m) => ({ default: m.MemberProgressPage })),
);
const MemberVideosPage = lazy(() =>
  import("./member/MemberVideosPage").then((m) => ({ default: m.MemberVideosPage })),
);
const NewVideoPage = lazy(() =>
  import("./member/NewVideoPage").then((m) => ({ default: m.NewVideoPage })),
);
const MemberVideoThreadPage = lazy(() =>
  import("./member/MemberVideoThreadPage").then((m) => ({ default: m.MemberVideoThreadPage })),
);
const MemberChatPage = lazy(() =>
  import("./member/MemberChatPage").then((m) => ({ default: m.MemberChatPage })),
);
const MePage = lazy(() => import("./member/MePage").then((m) => ({ default: m.MePage })));
const MemberAboutMePage = lazy(() =>
  import("./member/MemberAboutMePage").then((m) => ({ default: m.MemberAboutMePage })),
);

const CoachShell = lazy(() =>
  import("./coach/CoachShell").then((m) => ({ default: m.CoachShell })),
);
const CoachTodayPage = lazy(() =>
  import("./coach/CoachTodayPage").then((m) => ({ default: m.CoachTodayPage })),
);
const CoachClientsPage = lazy(() =>
  import("./coach/CoachClientsPage").then((m) => ({ default: m.CoachClientsPage })),
);
const CoachClientDetailPage = lazy(() =>
  import("./coach/CoachClientDetailPage").then((m) => ({ default: m.CoachClientDetailPage })),
);
const CoachVideosPage = lazy(() =>
  import("./coach/CoachVideosPage").then((m) => ({ default: m.CoachVideosPage })),
);
const CoachVideoReviewPage = lazy(() =>
  import("./coach/CoachVideoReviewPage").then((m) => ({ default: m.CoachVideoReviewPage })),
);
const CoachDraftsPage = lazy(() =>
  import("./coach/CoachDraftsPage").then((m) => ({ default: m.CoachDraftsPage })),
);
const CoachEscalationsPage = lazy(() =>
  import("./coach/CoachEscalationsPage").then((m) => ({ default: m.CoachEscalationsPage })),
);
const CoachExercisesPage = lazy(() =>
  import("./coach/CoachExercisesPage").then((m) => ({ default: m.CoachExercisesPage })),
);
const CoachProfilePage = lazy(() =>
  import("./coach/CoachProfilePage").then((m) => ({ default: m.CoachProfilePage })),
);
const CoachInvitationsPage = lazy(() =>
  import("./coach/CoachInvitationsPage").then((m) => ({ default: m.CoachInvitationsPage })),
);
const AdminPage = lazy(() => import("./admin/AdminPage").then((m) => ({ default: m.AdminPage })));
const CreditsPage = lazy(() =>
  import("./components/CreditsPage").then((m) => ({ default: m.CreditsPage })),
);

function RouteLoadingFallback() {
  return (
    <div style={{ padding: "2rem", textAlign: "center" }} role="status" aria-busy="true">
      <p>Loading…</p>
    </div>
  );
}

function RootRedirect() {
  const { isReady, isSignedIn, me, meLoading } = useAuth();
  if (!isReady || meLoading) {
    return <RouteLoadingFallback />;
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
    <Suspense fallback={<RouteLoadingFallback />}>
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
          <Route path="coaches/:coachId" element={<MemberCoachProfilePage />} />
          <Route path="sessions/:sessionId" element={<MemberSessionPage />} />
          <Route path="sessions/:sessionId/log" element={<WorkoutLoggerPage />} />
          <Route path="check-in/:logId" element={<CheckInPage />} />
          <Route path="history" element={<MemberHistoryPage />} />
          <Route path="progress" element={<MemberProgressPage />} />
          <Route path="videos" element={<MemberVideosPage />} />
          <Route path="videos/new" element={<NewVideoPage />} />
          <Route path="videos/:threadId" element={<MemberVideoThreadPage />} />
          <Route path="chat" element={<MemberChatPage />} />
          <Route path="me" element={<MePage />} />
          <Route path="about-me" element={<MemberAboutMePage />} />
          <Route
            path="credits"
            element={<CreditsPage backTo="/app/me" backLabel="← Back to Me" />}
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
          <Route index element={<CoachTodayPage />} />
          <Route path="clients" element={<CoachClientsPage />} />
          <Route path="clients/:linkId" element={<CoachClientDetailPage />} />
          <Route path="videos" element={<CoachVideosPage />} />
          <Route path="videos/:threadId" element={<CoachVideoReviewPage />} />
          <Route path="drafts" element={<CoachDraftsPage />} />
          <Route path="escalations" element={<CoachEscalationsPage />} />
          <Route path="exercises" element={<CoachExercisesPage />} />
          <Route path="profile" element={<CoachProfilePage />} />
          <Route path="invitations" element={<CoachInvitationsPage />} />
          <Route
            path="credits"
            element={<CreditsPage backTo="/coach/exercises" backLabel="← Back to Exercises" />}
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
    </Suspense>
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
