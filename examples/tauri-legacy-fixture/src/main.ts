import { invoke } from "@tauri-apps/api/core";
import { listen } from "@tauri-apps/api/event";

export interface ProjectSummary {
  name: string;
  file_count: number;
  tags: string[];
}

export async function bootstrap(): Promise<void> {
  await listen<{ message: string }>("app://ready", (event) => {
    console.log("Ready event:", event.payload.message);
  });

  const greeting = await invoke<string>("greet", { name: "Gouri" });
  console.log(greeting);

  const summary = await invoke<ProjectSummary>("summarize_project", {
    path: ".",
    includeHidden: false,
  });
  console.log("Project summary:", summary);
}

void bootstrap();
