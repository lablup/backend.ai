-- The GPU and Pod settings of the Kubernetes runtime of an execution environment (BEP-1099). A NULL
-- column is the default of the runtime; `disable_pod_groups` is false by default.

-- +goose Up

ALTER TABLE public.execution_environments ADD COLUMN gpu_driver text;
ALTER TABLE public.execution_environments ADD COLUMN gpu_device_class text;
ALTER TABLE public.execution_environments ADD COLUMN gpu_memory_capacity text;
ALTER TABLE public.execution_environments ADD COLUMN gpu_device_classes jsonb;
ALTER TABLE public.execution_environments ADD COLUMN gpu_device_attributes jsonb;
ALTER TABLE public.execution_environments ADD COLUMN entrypoint_image text;
ALTER TABLE public.execution_environments ADD COLUMN kernel_service_account text;
ALTER TABLE public.execution_environments ADD COLUMN volume_pvc_prefix text;
ALTER TABLE public.execution_environments ADD COLUMN cluster_domain text;
ALTER TABLE public.execution_environments ADD COLUMN disable_pod_groups boolean DEFAULT false NOT NULL;

ALTER TABLE public.execution_environments ADD CONSTRAINT ck_execution_environments_gpu_driver CHECK (gpu_driver IS NULL OR gpu_driver <> '');
ALTER TABLE public.execution_environments ADD CONSTRAINT ck_execution_environments_gpu_device_class CHECK (gpu_device_class IS NULL OR gpu_device_class <> '');
ALTER TABLE public.execution_environments ADD CONSTRAINT ck_execution_environments_gpu_memory_capacity CHECK (gpu_memory_capacity IS NULL OR gpu_memory_capacity <> '');
ALTER TABLE public.execution_environments ADD CONSTRAINT ck_execution_environments_gpu_device_classes CHECK (gpu_device_classes IS NULL OR jsonb_typeof(gpu_device_classes) = 'object');
ALTER TABLE public.execution_environments ADD CONSTRAINT ck_execution_environments_gpu_device_attributes CHECK (gpu_device_attributes IS NULL OR jsonb_typeof(gpu_device_attributes) = 'object');
ALTER TABLE public.execution_environments ADD CONSTRAINT ck_execution_environments_entrypoint_image CHECK (entrypoint_image IS NULL OR entrypoint_image <> '');
ALTER TABLE public.execution_environments ADD CONSTRAINT ck_execution_environments_kernel_service_account CHECK (kernel_service_account IS NULL OR kernel_service_account <> '');
ALTER TABLE public.execution_environments ADD CONSTRAINT ck_execution_environments_volume_pvc_prefix CHECK (volume_pvc_prefix IS NULL OR volume_pvc_prefix <> '');
ALTER TABLE public.execution_environments ADD CONSTRAINT ck_execution_environments_cluster_domain CHECK (cluster_domain IS NULL OR cluster_domain <> '');
