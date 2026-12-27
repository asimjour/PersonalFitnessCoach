import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";
import { createAppQueryClient } from "../App";
import { CreditsPage } from "./CreditsPage";
import { ExerciseImage, pictogramUrlFor } from "./ExerciseImage";

const server = setupServer();

beforeAll(() => {
  window.history.replaceState({}, "", "http://localhost:3000/");
  server.listen({ onUnhandledRequest: "error" });
});
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe("W10 ExerciseImage & pictogram fallback (W-EX1, W-EX2)", () => {
  it("renders exercise photo and opens lightbox with exact credit links on tap", async () => {
    const user = userEvent.setup();
    render(
      <ExerciseImage
        name="Back Squat"
        muscleGroup="quads"
        imageUrl="/exercise-images/back-squat.jpg"
        imageAuthor="Workout Guru"
        imageLicense="CC-BY-SA 4"
        imageLicenseUrl="https://creativecommons.org/licenses/by-sa/4.0/deed.en"
        imageSourceUrl="https://wger.de/en/exercise/1801/view/"
        size="lg"
      />,
    );

    const thumb = screen.getByRole("img", { name: "Back Squat exercise illustration" });
    expect(thumb).toHaveAttribute("src", "/exercise-images/back-squat.jpg");

    await user.click(screen.getByRole("button", { name: "View Back Squat image" }));
    const dialog = screen.getByRole("dialog", { name: "Back Squat image preview" });
    expect(dialog).toHaveTextContent("Photo: Workout Guru, CC-BY-SA 4, via wger");
    expect(screen.getByRole("link", { name: "CC-BY-SA 4" })).toHaveAttribute(
      "href",
      "https://creativecommons.org/licenses/by-sa/4.0/deed.en",
    );
    expect(screen.getByRole("link", { name: "wger" })).toHaveAttribute(
      "href",
      "https://wger.de/en/exercise/1801/view/",
    );

    await user.click(screen.getByRole("button", { name: "Close" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("falls back to original muscle-group SVG pictogram when no photo is set", async () => {
    const user = userEvent.setup();
    expect(pictogramUrlFor("core")).toBe("/exercise-pictograms/core.svg");
    expect(pictogramUrlFor("unknown_group")).toBe("/exercise-pictograms/default.svg");

    render(<ExerciseImage name="Farmer Carry" muscleGroup="core" imageUrl="" size="md" />);
    const img = screen.getByRole("img", { name: "Farmer Carry muscle group pictogram" });
    expect(img).toHaveAttribute("src", "/exercise-pictograms/core.svg");

    await user.click(screen.getByRole("button", { name: "View Farmer Carry image" }));
    expect(screen.getByRole("dialog")).toHaveTextContent(/Spotter original core pictogram/i);
  });
});

describe("W10 CreditsPage (W-EX3)", () => {
  it("lists shared exercises with wger credits and excludes exercises without images", async () => {
    server.use(
      http.get("http://localhost:3000/v1/exercises", () =>
        HttpResponse.json({
          items: [
            {
              id: "11111111-1111-4111-8111-111111111111",
              name: "Back Squat",
              description: "Barbell squat",
              muscle_group: "quads",
              equipment: "barbell",
              owner_coach_id: null,
              image_url: "/exercise-images/back-squat.jpg",
              image_author: "Workout Guru",
              image_license: "CC-BY-SA 4",
              image_license_url: "https://creativecommons.org/licenses/by-sa/4.0/deed.en",
              image_source_url: "https://wger.de/en/exercise/1801/view/",
              created_at: "2026-01-01T00:00:00Z",
            },
            {
              id: "22222222-2222-4222-8222-222222222222",
              name: "Farmer Carry",
              description: "Loaded walk",
              muscle_group: "core",
              equipment: "dumbbell",
              owner_coach_id: null,
              image_url: "",
              image_author: "",
              image_license: "",
              image_license_url: "",
              image_source_url: "",
              created_at: "2026-01-01T00:00:00Z",
            },
          ],
          next_cursor: null,
        }),
      ),
    );

    const qc = createAppQueryClient();
    qc.setDefaultOptions({ queries: { retry: false } });
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <CreditsPage backTo="/app/me" backLabel="← Back to Me" />
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(await screen.findByText("Back Squat")).toBeInTheDocument();
    expect(screen.getByText(/Photo: Workout Guru/)).toBeInTheDocument();
    expect(screen.queryByText("Farmer Carry")).not.toBeInTheDocument();
  });
});
