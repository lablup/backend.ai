# device model store

device model 참조를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## 참조하는 device model 은 삭제하지 않는다

- 장치, 커널, 커널 그룹, 리비전(요청한 종류), 배포를 기다리는 deployment group component(저장한 값)가 참조하는 장치 종류는 삭제되지 않고 `device_model_names` 는 종류와 함께 삭제된다. `kernel_devices` 는 그 커널이나 replica 와 함께 삭제되며 참조하는 장치의 삭제를 막으므로, 그 기록이 있는 agent 는 삭제되지 않는다.
- 제조사를 모르면 `device_models.vendor` 는 NULL 이다. 장치 종류가 있는 커널은 장치 메모리가 있고, 메모리만 있는 커널은 모델 이름이 없는 장치를 받았다. 모델 이름, 장치, 커널의 메모리는 참조하는 장치 종류의 메모리와 같다.

