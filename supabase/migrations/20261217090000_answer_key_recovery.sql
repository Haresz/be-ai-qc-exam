-- Answer-key recovery: distinguish AI-produced keys from teacher-entered keys.
alter table public.answer_keys
  add column input_method text not null default 'ai'
  check (input_method in ('ai', 'manual'));
