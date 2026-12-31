import { useCallback, useEffect, useState } from 'react';
import { ClaudeDefaults, Defaults, Projects, SaveDefaults } from '@bindings/app';
import type { config, setup } from '@/lib/models';
import { AddProject } from './views/AddProject';
import { inheritedChoice, NO_CHOICE } from './views/ModelPicker';
import { ProjectView } from './views/ProjectView';
import { message } from './views/shared';
import { ProjectSwitcher, TitleBar, type Place } from './views/TitleBar';

export function App() {
  const [projects, setProjects] = useState<setup.ProjectStatus[]>();
  const [place, setPlace] = useState<Place>();
  const [error, setError] = useState<string>();
  const [defaults, setDefaults] = useState<config.ModelChoice>(NO_CHOICE);
  const [claude, setClaude] = useState<config.ModelChoice>(NO_CHOICE);

  const refresh = useCallback(
    () =>
      Projects()
        .then((loaded) => {
          const list = loaded ?? [];
          setProjects(list);
          return list;
        })
        .catch((err) => {
          setError(message(err));
          return [];
        }),
    [],
  );

  const showFirst = (loaded: setup.ProjectStatus[]) => setPlace(loaded[0] ? { kind: 'project', path: loaded[0].path } : { kind: 'add' });

  useEffect(() => {
    refresh().then(showFirst);
    Defaults()
      .then(setDefaults)
      .catch((err) => setError(message(err)));
  }, [refresh]);

  const projectPath = place?.kind === 'project' ? place.path : '';
  useEffect(() => {
    ClaudeDefaults(projectPath)
      .then(setClaude)
      .catch((err) => setError(message(err)));
  }, [projectPath]);

  const saveDefaults = (next: config.ModelChoice) => {
    setDefaults(next);
    SaveDefaults(next).catch((err) => setError(message(err)));
  };

  if (error) return <p className="p-8 text-sm text-destructive">{error}</p>;
  if (!projects) return null;

  const project = place?.kind === 'project' ? projects.find((candidate) => candidate.path === place.path) : undefined;
  const switcher = <ProjectSwitcher projects={projects} place={place} onSelect={setPlace} defaults={defaults} claude={claude} onDefaults={saveDefaults} />;

  return (
    <div className="flex h-svh flex-col overflow-hidden bg-background text-foreground">
      {project ? (
        <ProjectView key={project.path} project={project} switcher={switcher} defaults={inheritedChoice(project.defaults, inheritedChoice(defaults, claude))} onRemoved={() => refresh().then(showFirst)} />
      ) : (
        <>
          <TitleBar>{switcher}</TitleBar>
          <div className="min-h-0 flex-1 overflow-y-auto">
            <div className="mx-auto max-w-3xl px-6 pt-6 pb-16">
              <AddProject onAdded={(path) => refresh().then(() => setPlace({ kind: 'project', path }))} />
            </div>
          </div>
        </>
      )}
    </div>
  );
}
