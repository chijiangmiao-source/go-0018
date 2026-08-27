# 低轨星窗避碰裁决与上注授权系统

## 项目目标

实现一个面向低轨卫星编队会合事件的单体 Web 系统。系统在事件收集期并发接收多测轨源的轨道预报、碰撞概率区间、候选机动方案及卫星健康快照；到达裁决截止时刻后，以数据库事务冻结证据快照，验证预报新鲜度、健康一致性、机动约束和剩余上注窗口，再通过整数定标算法产生授权、保持、重新评估或终止结论。授权结果写入只追加存储，包含完整证据清单和确定性摘要，迟到数据只能作为审计记录，不能改变已冻结快照。后端使用 Go、标准 HTTP 路由和 SQLite 持久化，提供嵌入式静态前端；前端使用 TypeScript 与固定版本构建工具，提交 package.json 和锁文件并支持离线确定性构建。生产 Go 代码规划为约 24—28 个文件、2200—2800 行，分布于 cmd/server、internal/domain、internal/store、internal/validation、internal/adjudication、internal/httpapi 六个目录；页面与前端构建产物不计入 Go 行数。初始主线应具备清晰依赖边界和稳定错误契约，以便从同一 main 独立派生十个 Bug 分支，分别覆盖序号竞争、幂等误判、版本冲突、时钟边界、舍入错误、陈旧预报、健康矛盾、非法迁移、冻结后污染和重启重复授权。

## 端到端业务流程

1. 创建会合事件：操作者提交事件标识、两颗编队卫星、收集开始时间、裁决截止时间、上注窗口结束时间、预报最大年龄及风险阈值。服务校验时间顺序后创建 COLLECTING 状态和初始乐观版本号；同一事件标识重复创建返回稳定冲突错误。
2. 并发收集证据：各测轨源按事件、来源标识和单调来源序号上传预报版本，并携带全局幂等键与预期事件版本。相同幂等键和相同规范化载荷返回原结果；相同键不同载荷返回幂等键复用错误；落后或重复来源序号不替换当前版本；并发写入仅有一个事务提交，其他请求获得可重试的版本冲突。候选方案和健康快照采用相同幂等与乐观控制规则。
3. 冻结事件：后台截止扫描器或显式裁决请求通过可注入时钟确认 now 大于等于裁决截止时间，并在单个事务中把状态从 COLLECTING 迁移为 PENDING_DECISION、记录 frozen_at、冻结事件版本以及各类证据行的确定性排序清单。两个并发冻结者只能有一个成功，失败者读取并复用既有冻结结果。
4. 校验证据：裁决器只读取冻结清单。每颗卫星必须存在截止前的健康快照；参与裁决的预报必须在截止时刻仍满足最大年龄；不同来源对卫星身份、轨道历元或健康关键字段存在不可调和矛盾时，不允许授权。候选方案必须满足剩余燃料、最大脉冲、姿态模式、禁推时间段、最小执行准备时间及上注窗口等约束。
5. 确定性裁决：所有概率使用十亿分之一整数，速度增量使用微米每秒，燃料使用毫克，时间使用 Unix 纳秒。十进制定标采用十进制字符串解析和四舍五入到偶数；禁止浮点参与排序。可行方案按机动后碰撞概率上界升序、风险下降量降序、燃料消耗升序、执行时间升序、方案标识字节序升序排列，首项成为唯一方案。若首项上界仍超过授权阈值则进入 HOLD 并安排重新评估；若无新鲜预报则 HOLD；若健康状态禁止推力、上注窗口已关闭或事件数据具有不可恢复矛盾则 TERMINATED。
6. 生成授权包：仅 AUTHORIZED 结果生成一次授权包。包内包含事件与冻结版本、选定方案、执行时间、整数单位参数、所有证据内容摘要、算法版本、裁决时间和前一审计摘要。字段按固定顺序规范化后计算 SHA-256；授权包记录不可更新、不可删除，同一事件受唯一约束保护。状态迁移与包写入必须在同一事务提交。
7. 保持与重新评估：可恢复性不足产生 HOLD，并记录稳定原因码和 next_evaluation_at。只有补充了更高来源序号的证据且显式开启新一轮收集后，事件版本递增并回到 COLLECTING；原冻结清单永久保留。超过上注窗口、健康恶化为不可执行或达到最大重评次数时转为 TERMINATED。
8. 重启恢复：启动时执行模式校验，查找处于 PENDING_DECISION 的事件并依据已持久化冻结清单继续裁决；若授权包已经存在，则验证摘要并恢复 AUTHORIZED，而不再次选择或写包。扫描 COLLECTING、HOLD 事件时始终使用注入时钟和事务锁，保证相同数据库与输入得到相同状态及摘要。

## 核心组件与职责

1. 事件状态机：定义 COLLECTING、PENDING_DECISION、AUTHORIZED、HOLD、TERMINATED 状态、允许迁移、冻结轮次、重评上限和稳定领域错误；负责确保每次迁移携带预期版本并写入审计记录。
2. 预报版本仓：基于 SQLite 保存事件、分来源预报版本、风险区间、健康快照、候选方案、幂等记录和冻结证据清单；实现事务、来源序号比较、乐观锁、只追加历史及启动恢复查询。
3. 方案约束校验器：验证预报新鲜度、风险区间、健康快照一致性、燃料与脉冲预算、姿态与禁推窗口、执行准备时间和上注期限，输出按固定顺序排列的原因码。
4. 并发裁决器：协调截止扫描、单事件互斥与数据库竞争，使用整数定标量排名候选方案，确定授权、保持、重评或终止结果，并确保重试与重启不会改变选择。
5. 授权包存储：规范化序列化冻结证据与裁决结果，生成 SHA-256 摘要，强制事件级唯一性和不可变写入，支持摘要复验及审计链查询。
6. 服务接口：提供 JSON HTTP API、后台截止扫描器、健康检查和真实单页控制台；页面可创建事件、上传固定格式证据、查看冻结清单、裁决原因、授权摘要及恢复状态。

## 领域规则与不变量

1. 时间规则：collect_from < decision_deadline < uplink_window_end；只有注入时钟达到 decision_deadline 才可冻结，只有计划执行时间和授权提交时间均不晚于 uplink_window_end 才可授权。等于截止时间视为可冻结，等于窗口结束时间仍有效，晚一个纳秒即无效。
2. 状态规则：正常路径为 COLLECTING→PENDING_DECISION→AUTHORIZED、HOLD 或 TERMINATED；HOLD 可在新证据和重评配额允许时开启新轮次并转回 COLLECTING，也可转为 TERMINATED；AUTHORIZED 与 TERMINATED 为终态。任何其他迁移返回 ERR_ILLEGAL_TRANSITION。
3. 并发规则：每次写操作必须提交 expected_version。成功后事件版本加一；版本不符返回 ERR_VERSION_CONFLICT。来源序号仅在同一事件和来源内单调增加，较小序号返回 ERR_SOURCE_SEQUENCE_STALE；相同序号同载荷视为重复成功，不同载荷返回 ERR_SOURCE_SEQUENCE_COLLISION。
4. 幂等规则：幂等键在所有证据写接口间全局唯一，并保存请求类型、规范化请求摘要和首次响应。完全重放返回首次 HTTP 状态、资源标识和事件版本；键相同但请求摘要不同返回 ERR_IDEMPOTENCY_REUSE。
5. 定标与舍入规则：概率以 0—1000000000 表示闭区间，十进制输入最多接受 12 位小数并按 round-half-to-even 转换；风险下降量为机动前上界减机动后上界。燃料、速度增量和时间均使用有界 int64，运算前检查溢出，任何浮点输入、NaN 表示或越界值返回 ERR_INVALID_SCALED_VALUE。
6. 冻结规则：每轮冻结清单包含截止前已接受证据的主键、内容摘要和来源序号，按类别、来源、序号、主键排序。冻结后的数据仍可写入历史，但标记为 late_for_round，既不能加入该轮清单，也不能触发授权包重算。
7. 健康与约束规则：同一卫星在冻结清单内最高序号快照必须唯一；若同一逻辑观测时刻的关键字段互斥，返回 ERR_HEALTH_CONTRADICTION。健康禁止推力、燃料低于方案需求、脉冲超限、姿态不兼容、执行时间落入禁推区间或准备时间不足均使方案不可行，并返回固定排序的原因码。
8. 结论规则：至少一个可行且机动后风险上界不高于授权阈值时选择排序首项并授权；证据缺失、全部方案暂时不可行或风险仍高时 HOLD；HOLD 以 next_evaluation_at 表达重新评估；健康禁止推力、不可恢复矛盾、窗口关闭或重评次数耗尽时 TERMINATED。

## 数据模型与持久化

1. conjunction_events：event_id、primary_satellite_id、secondary_satellite_id、collect_from_ns、decision_deadline_ns、uplink_end_ns、forecast_max_age_ns、authorization_threshold_ppb、state、round_no、reevaluation_count、max_reevaluations、next_evaluation_ns、version、created_at_ns、updated_at_ns。
2. forecast_versions：forecast_id、event_id、source_id、source_sequence、epoch_ns、valid_until_ns、pre_maneuver_low_ppb、pre_maneuver_high_ppb、payload_digest、accepted_event_version、created_at_ns；对 event_id/source_id/source_sequence 建唯一索引并保留全部历史。
3. health_snapshots：snapshot_id、event_id、satellite_id、source_id、source_sequence、observed_at_ns、thruster_enabled、attitude_mode、fuel_mg、max_impulse_um_s、payload_digest、created_at_ns。
4. maneuver_candidates：candidate_id、event_id、forecast_id、satellite_id、execute_at_ns、delta_v_um_s、fuel_cost_mg、required_attitude、post_risk_low_ppb、post_risk_high_ppb、constraint_payload、payload_digest、created_at_ns。
5. freeze_rounds 与 frozen_evidence：event_id、round_no、frozen_at_ns、frozen_event_version、status；以及 evidence_kind、evidence_id、source_id、source_sequence、content_digest、stable_order。冻结轮次和成员只追加。
6. adjudication_results：event_id、round_no、outcome、selected_candidate_id、ordered_reason_codes、algorithm_version、decided_at_ns、result_digest；每轮至多一条。
7. authorization_packages：package_id、event_id、round_no、canonical_payload、package_digest、previous_audit_digest、created_at_ns；event_id 唯一，数据库触发器拒绝 UPDATE 和 DELETE。
8. idempotency_records 与 audit_entries：幂等键、操作类型、request_digest、response_code、response_body_digest、resource_id、event_version；审计项保存递增序号、事件版本、动作、原因码、前摘要与本摘要。

## 公开接口

1. POST /api/v1/events 创建事件；GET /api/v1/events/{id} 返回当前状态、版本、轮次和关键时间；GET /api/v1/events 按状态分页，排序固定为 deadline、event_id。
2. POST /api/v1/events/{id}/forecasts、/health-snapshots、/candidates 接收证据。请求头必须包含 Idempotency-Key 和 If-Match-Version；响应明确 accepted、duplicate、late_for_round 和新事件版本。
3. POST /api/v1/events/{id}/freeze 在到达截止后冻结；POST /api/v1/events/{id}/adjudicate 执行或恢复裁决；POST /api/v1/events/{id}/reopen 从 HOLD 开启新轮次。所有接口返回机器可断言的 code、message、event_id、event_version。
4. GET /api/v1/events/{id}/freeze-rounds/{round} 返回稳定排序的冻结证据清单；GET /api/v1/events/{id}/decision 返回结果和原因码；GET /api/v1/events/{id}/authorization 返回规范化授权包及摘要。
5. GET /api/v1/events/{id}/audit 返回摘要链；GET /health/live 仅检查进程；GET /health/ready 检查数据库模式、写事务和恢复扫描状态。
6. GET / 提供真实单页控制台。前端通过上述 API 展示事件时间轴、并发上传结果、冻结证据、约束失败原因和授权摘要；使用 TypeScript、package.json、固定 lockfile、固定 Node 引擎与 npm ci && npm run build，Go 服务以 embed 提供构建产物。

## 失败边界

1. 输入与领域边界：畸形 JSON、未知字段、非法定标数值、风险区间倒置和无效时间顺序在进入事务前拒绝；错误码分别稳定为 ERR_BAD_REQUEST、ERR_INVALID_SCALED_VALUE、ERR_INVALID_RISK_INTERVAL 和 ERR_INVALID_TIME_WINDOW。
2. 并发写边界：SQLite busy、乐观版本冲突和来源序号碰撞不得被混为内部错误；前两者分别映射为可重试的 ERR_STORE_BUSY、ERR_VERSION_CONFLICT，序号冲突映射为不可重试的 ERR_SOURCE_SEQUENCE_COLLISION。
3. 冻结事务边界：事件迁移、冻结轮次与全部清单成员必须原子提交；中途失败不得留下 PENDING_DECISION 空清单。重复调用读取已有轮次，不创建第二份冻结清单。
4. 裁决边界：约束校验和排序是无副作用纯逻辑；持久化结果时再次比较 frozen_event_version。版本或冻结摘要变化返回 ERR_FROZEN_SNAPSHOT_CONFLICT，不得以新数据静默重算。
5. 授权边界：状态迁移、裁决结果和授权包在同一事务提交；唯一约束冲突后必须读取旧包并比较摘要，相同则视为幂等恢复，不同则返回 ERR_AUTHORIZATION_DIGEST_MISMATCH 并保持原包。
6. 恢复边界：数据库损坏、模式版本不支持、授权包摘要失败时服务 readiness 失败且不启动截止扫描；单个事件恢复失败写入审计并隔离该事件，不能阻塞其他事件。

## 验收标准

1. 项目包含可编译运行的 Go 后端和真实 Web 页面；生产 Go 代码至少 20 个文件、2000—3000 有效行且目标约 2500 行，覆盖至少 4 个有实际职责的包；前端包含 package.json、锁文件，并能以固定依赖完成确定性构建。
2. 事件仅允许规定的 COLLECTING、PENDING_DECISION、AUTHORIZED、HOLD、TERMINATED 迁移；缺证据可保持并安排重评，不可恢复恶化会终止，非法迁移返回稳定错误。
3. 多测轨源并发更新正确执行来源序号、幂等键与 expected_version 规则；竞争只有一个提交者，完全重放可复现首次响应，所有冲突均有稳定错误码。
4. 全部时间判断使用可注入时钟；全部风险与约束运算使用整数定标量、溢出检查和 round-half-to-even，固定输入在不同运行中得到相同候选顺序。
5. 过期预报、矛盾健康快照、不可行方案、非法迁移和持久化竞争均产生规定的可断言错误或原因码，且不会留下部分冻结、部分裁决或部分授权数据。
6. 截止冻结后到达的任何预报、快照或方案不会进入旧轮次、改变既有决定或改变授权摘要；授权包不可更新、不可删除且每个事件最多一个。
7. 在冻结、裁决和授权事务边界分别模拟进程重启后，恢复流程不会重复裁决、重复建包或生成不同摘要；相同数据库最终收敛到相同状态。
8. 公开测试至少分布在 4 个测试文件并包含不少于 12 个用例，统一使用固定轨道样例、伪时钟、临时 SQLite 数据库、并发屏障和确定性哈希；同一初始 main 可独立派生并捕获十类指定 Bug 分支。

## 确定性测试场景

1. state_machine_test.go：验证正常授权路径 COLLECTING→PENDING_DECISION→AUTHORIZED，并确认终态不可迁移。
2. state_machine_test.go：缺少新鲜预报时进入 HOLD，写入 next_evaluation_at，补充高序号证据后开启下一轮。
3. state_machine_test.go：健康恶化、上注窗口关闭及重评次数耗尽分别确定性进入 TERMINATED。
4. forecast_store_test.go：并发屏障同时提交相同 expected_version 的不同来源更新，断言仅一个成功且另一方得到 ERR_VERSION_CONFLICT。
5. forecast_store_test.go：相同幂等键与同载荷重放首次响应，相同键不同载荷返回 ERR_IDEMPOTENCY_REUSE。
6. forecast_store_test.go：覆盖来源序号落后、同序号同载荷和同序号不同载荷三种结果。
7. validation_test.go：伪时钟精确位于截止、预报过期边界和上注结束后一纳秒，验证闭开边界行为。
8. validation_test.go：固定健康快照触发矛盾、燃料不足、脉冲超限、姿态不兼容和禁推窗口，并验证原因码固定排序。
9. scaling_test.go：验证 12 位小数到 ppb 的 round-half-to-even、正中间值、上下邻值、边界值和 int64 溢出拒绝。
10. adjudication_test.go：多个可行方案在风险上界、风险下降、燃料、执行时间及标识上逐层打平，最终仍选择唯一固定方案。
11. freeze_test.go：冻结前后用并发屏障提交迟到预报，断言冻结清单成员与摘要不受调度顺序影响。
12. authorization_test.go：使用固定证据生成授权包，逐字节断言规范化载荷和已知 SHA-256；尝试 UPDATE、DELETE 均被数据库拒绝。
13. recovery_test.go：在已冻结未裁决、已裁决未响应和授权提交后模拟重启，断言恢复状态、包数量和摘要完全一致。
14. http_api_test.go：通过 HTTP 完成创建、上传、冻结、裁决和读取授权，验证状态码、稳定错误结构、If-Match-Version 及迟到标志。
15. frontend_contract_test.go：检查嵌入页面可访问、静态资源内容类型正确，并用固定 API fixture 验证页面依赖的 JSON 字段契约。

## 组件追踪关系

1. 事件状态机对应状态迁移、重评和终态规则，主要由 state_machine_test.go 及非法迁移 HTTP 测试覆盖。
2. 预报版本仓对应多源序号、幂等、乐观锁、冻结清单和重启恢复，由 forecast_store_test.go、freeze_test.go、recovery_test.go 覆盖。
3. 方案约束校验器对应新鲜度、健康一致性、窗口、燃料、脉冲和姿态规则，由 validation_test.go 与 scaling_test.go 覆盖。
4. 并发裁决器对应注入时钟、整数排名、唯一选择和竞争收敛，由 adjudication_test.go、freeze_test.go 及 recovery_test.go 覆盖。
5. 授权包存储对应规范化哈希、只追加约束、事件唯一性及摘要复验，由 authorization_test.go 和 recovery_test.go 覆盖。
6. 服务接口对应 JSON API、错误契约、恢复健康状态及真实前端，由 http_api_test.go 和 frontend_contract_test.go 覆盖。

## 独特性

该计划专注于低轨卫星编队在单次地面站可见窗口中的证据冻结与避碰上注授权，把多源测轨序列竞争、整数风险排序、可恢复保持轮次和不可变授权摘要串成一个事务化工作流；其复杂度来自航天时限、并发裁决及重启一致性，而非通用任务管理、告警平台或无关子系统。
