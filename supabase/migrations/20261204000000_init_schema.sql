-- ai-qc-exam: initial schema
-- Tables: exams, answer_keys, scoring_configs, submissions, submission_results
-- Points are stored as integer centipoints (1 point = 100) to avoid float errors.
-- Run in Supabase SQL Editor, or place in supabase/migrations and run `supabase db push`.

-- ---------------------------------------------------------------------------
-- Shared helper: keep updated_at fresh
-- ---------------------------------------------------------------------------
create or replace function public.set_updated_at()
returns trigger
language plpgsql
set search_path = ''
as $$
begin
  new.updated_at = now();
  return new;
end;
$$;

-- ---------------------------------------------------------------------------
-- exams
-- ---------------------------------------------------------------------------
create table public.exams (
  id          uuid primary key default gen_random_uuid(),
  teacher_id  uuid not null references auth.users (id) on delete cascade,
  title       text not null check (char_length(btrim(title)) between 1 and 200),
  subject     text check (subject is null or char_length(subject) <= 100),
  class_name  text check (class_name is null or char_length(class_name) <= 50),
  status      text not null default 'draft'
              check (status in ('draft', 'key_review', 'key_confirmed', 'archived')),
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now(),
  -- lets child tables prove they belong to the same teacher as the exam
  unique (id, teacher_id)
);

create index exams_teacher_status_idx on public.exams (teacher_id, status, created_at desc);

create trigger exams_set_updated_at
  before update on public.exams
  for each row execute function public.set_updated_at();

-- ---------------------------------------------------------------------------
-- answer_keys (one per exam)
-- extracted = raw AI result; confirmed = what the teacher approved.
-- Grading must always use `confirmed`.
-- Item shape: { "value": "a", "raw_text": "a.", "status": "clear|ambiguous|blank|unreadable" }
-- Example extracted/confirmed:
--   { "sections": {
--       "multiple_choice": { "1": { "value": "a", "raw_text": "a", "status": "clear" } },
--       "essay": { "1": { "value": "kanguru berasal dari australia", "raw_text": "...", "status": "clear" } }
--   } }
-- ---------------------------------------------------------------------------
create table public.answer_keys (
  id                 uuid primary key default gen_random_uuid(),
  exam_id            uuid not null,
  teacher_id         uuid not null,
  image_paths        text[] not null default '{}',
  extraction_status  text not null default 'idle'
                     check (extraction_status in ('idle', 'processing', 'done', 'failed')),
  error_code         text,
  attempts           integer not null default 0 check (attempts >= 0),
  locked_until       timestamptz,
  extracted          jsonb check (extracted is null or jsonb_typeof(extracted) = 'object'),
  confirmed          jsonb check (confirmed is null or jsonb_typeof(confirmed) = 'object'),
  confirmed_at       timestamptz,
  model              text,
  prompt_version     text,
  created_at         timestamptz not null default now(),
  updated_at         timestamptz not null default now(),
  unique (exam_id),
  foreign key (exam_id, teacher_id) references public.exams (id, teacher_id) on delete cascade,
  check ((confirmed is null) = (confirmed_at is null))
);

-- worker claim query: find processing rows that are unlocked or whose lock expired
create index answer_keys_claim_idx on public.answer_keys (locked_until)
  where extraction_status = 'processing';
create index answer_keys_teacher_idx on public.answer_keys (teacher_id);

create trigger answer_keys_set_updated_at
  before update on public.answer_keys
  for each row execute function public.set_updated_at();

-- ---------------------------------------------------------------------------
-- scoring_configs (one per exam)
-- config example:
--   { "target_total": 100,
--     "sections": [
--       { "type": "multiple_choice", "question_count": 20, "points_each": 2, "penalty_each": 0 },
--       { "type": "essay", "question_count": 5, "points_each": 12, "strictness": "medium",
--         "per_question_points": { "3": 20 } } ] }
-- notes = free-text hint for the AI essay grader (treated as data, not instructions)
-- ---------------------------------------------------------------------------
create table public.scoring_configs (
  id          uuid primary key default gen_random_uuid(),
  exam_id     uuid not null,
  teacher_id  uuid not null,
  config      jsonb not null check (jsonb_typeof(config) = 'object'),
  notes       text check (notes is null or char_length(notes) <= 2000),
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now(),
  unique (exam_id),
  foreign key (exam_id, teacher_id) references public.exams (id, teacher_id) on delete cascade
);

create index scoring_configs_teacher_idx on public.scoring_configs (teacher_id);

create trigger scoring_configs_set_updated_at
  before update on public.scoring_configs
  for each row execute function public.set_updated_at();

-- ---------------------------------------------------------------------------
-- submissions (one per student answer sheet)
-- upload_id is generated by the client so retries never create duplicates.
-- ---------------------------------------------------------------------------
create table public.submissions (
  id            uuid primary key default gen_random_uuid(),
  exam_id       uuid not null,
  teacher_id    uuid not null,
  upload_id     uuid not null,
  student_name  text check (student_name is null or char_length(student_name) <= 150),
  absen         integer check (absen is null or absen > 0),
  class_name    text check (class_name is null or char_length(class_name) <= 50),
  image_paths   text[] not null default '{}',
  status        text not null default 'processing'
                check (status in ('processing', 'review_needed', 'graded', 'failed')),
  error_code    text,
  attempts      integer not null default 0 check (attempts >= 0),
  locked_until  timestamptz,
  created_at    timestamptz not null default now(),
  updated_at    timestamptz not null default now(),
  unique (id, teacher_id),
  unique (teacher_id, upload_id),
  foreign key (exam_id, teacher_id) references public.exams (id, teacher_id) on delete cascade
);

create index submissions_exam_idx on public.submissions (exam_id, created_at desc);
create index submissions_teacher_idx on public.submissions (teacher_id);
create index submissions_claim_idx on public.submissions (locked_until)
  where status = 'processing';

create trigger submissions_set_updated_at
  before update on public.submissions
  for each row execute function public.set_updated_at();

-- ---------------------------------------------------------------------------
-- submission_results (one per submission)
-- extracted    = what AI read from the sheet
-- ai_result    = AI/code grading breakdown (per question: expected, given, awarded, max, status, reason)
-- final_result = same shape after teacher edits (NULL until the teacher saves)
-- Never overwrite ai_result when the teacher edits.
-- ---------------------------------------------------------------------------
create table public.submission_results (
  id                       uuid primary key default gen_random_uuid(),
  submission_id            uuid not null,
  teacher_id               uuid not null,
  extracted                jsonb check (extracted is null or jsonb_typeof(extracted) = 'object'),
  ai_result                jsonb check (ai_result is null or jsonb_typeof(ai_result) = 'object'),
  final_result             jsonb check (final_result is null or jsonb_typeof(final_result) = 'object'),
  ai_total_centipoints     integer check (ai_total_centipoints is null or ai_total_centipoints >= 0),
  final_total_centipoints  integer check (final_total_centipoints is null or final_total_centipoints >= 0),
  max_centipoints          integer check (max_centipoints is null or max_centipoints >= 0),
  model                    text,
  prompt_version           text,
  finalized_at             timestamptz,
  created_at               timestamptz not null default now(),
  updated_at               timestamptz not null default now(),
  unique (submission_id),
  foreign key (submission_id, teacher_id) references public.submissions (id, teacher_id) on delete cascade,
  check ((final_result is null) = (finalized_at is null))
);

create index submission_results_teacher_idx on public.submission_results (teacher_id);

create trigger submission_results_set_updated_at
  before update on public.submission_results
  for each row execute function public.set_updated_at();

-- ---------------------------------------------------------------------------
-- Row Level Security: a teacher only sees their own rows.
-- The Go API connects with a server role and also filters by teacher_id;
-- RLS is the second wall for any direct client access.
-- ---------------------------------------------------------------------------
alter table public.exams              enable row level security;
alter table public.answer_keys        enable row level security;
alter table public.scoring_configs    enable row level security;
alter table public.submissions        enable row level security;
alter table public.submission_results enable row level security;

create policy exams_owner on public.exams
  for all to authenticated
  using (teacher_id = (select auth.uid()))
  with check (teacher_id = (select auth.uid()));

create policy answer_keys_owner on public.answer_keys
  for all to authenticated
  using (teacher_id = (select auth.uid()))
  with check (teacher_id = (select auth.uid()));

create policy scoring_configs_owner on public.scoring_configs
  for all to authenticated
  using (teacher_id = (select auth.uid()))
  with check (teacher_id = (select auth.uid()));

create policy submissions_owner on public.submissions
  for all to authenticated
  using (teacher_id = (select auth.uid()))
  with check (teacher_id = (select auth.uid()));

create policy submission_results_owner on public.submission_results
  for all to authenticated
  using (teacher_id = (select auth.uid()))
  with check (teacher_id = (select auth.uid()));

-- ---------------------------------------------------------------------------
-- Storage: private bucket for answer key and answer sheet photos.
-- Object path convention: {teacher_id}/{exam_id}/{file}
-- ---------------------------------------------------------------------------
insert into storage.buckets (id, name, public, file_size_limit, allowed_mime_types)
values (
  'exam-images',
  'exam-images',
  false,
  10485760,
  array['image/jpeg', 'image/png', 'image/webp']
)
on conflict (id) do nothing;

create policy exam_images_select_own on storage.objects
  for select to authenticated
  using (bucket_id = 'exam-images' and (storage.foldername(name))[1] = (select auth.uid())::text);

create policy exam_images_insert_own on storage.objects
  for insert to authenticated
  with check (bucket_id = 'exam-images' and (storage.foldername(name))[1] = (select auth.uid())::text);

create policy exam_images_delete_own on storage.objects
  for delete to authenticated
  using (bucket_id = 'exam-images' and (storage.foldername(name))[1] = (select auth.uid())::text);