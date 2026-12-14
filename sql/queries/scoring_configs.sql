-- name: GetScoringExamContext :one
select e.status, ak.confirmed
from public.exams e
left join public.answer_keys ak on ak.exam_id = e.id and ak.teacher_id = e.teacher_id
where e.id = $1
  and e.teacher_id = $2;

-- name: GetScoringConfig :one
select *
from public.scoring_configs
where exam_id = $1
  and teacher_id = $2;

-- name: UpsertScoringConfig :one
insert into public.scoring_configs (exam_id, teacher_id, config, notes)
values ($1, $2, $3, $4)
on conflict (exam_id) do update
set config = excluded.config,
    notes = excluded.notes,
    updated_at = now()
where public.scoring_configs.teacher_id = excluded.teacher_id
returning *;
