<?php
// Uses BambooHR's PHP library, as it is published, against SereneHR. The only thing about
// SereneHR here is the address. clients_test.go starts the server, and checks that every
// operation that SereneHR has was used.

require __DIR__ . '/vendor/autoload.php';

use BhrSdk\ApiException;
use BhrSdk\Client\ApiClient;
use BhrSdk\Model;

function same(string $what, mixed $got, mixed $wanted): void {
    if ($got !== $wanted) {
        throw new Exception("$what: got " . var_export($got, true) . ', wanted ' . var_export($wanted, true));
    }
}

function connect(string $key): ApiClient {
    return (new ApiClient())->withApiKey($key)->withHost(getenv('SITE'))->withRetries(0)->build();
}

$client = connect(getenv('API_KEY'));
$policy = (int) getenv('POLICY');
$category = (int) getenv('CATEGORY');
$growing = (int) getenv('GROWING');
$start = '2020-01-01T00:00:00Z'; // the library can't put a DateTime in an address, here and below

// What there is
$fields = $client->fieldMetadata();
$names = [];
foreach ($fields->listFields() as $f) {
    $names[$f->getAlias()] = $f->getName();
}
same('a field', $names['firstName'], 'First Name');
$department = null;
foreach ($fields->listListFields() as $list) {
    if ($list->getAlias() === 'department') {
        $department = (string) $list->getFieldId();
    }
}
$changed = $fields->updateListFieldValues($department, new Model\ListFieldValues(['options' => [new Model\ListFieldValuesOptionsInner(['value' => 'Workshop H'])]]));
$options = $changed->getOptions();
same('a new department', end($options)->getName(), 'Workshop H');
same('tables', in_array('jobInfo', array_map(fn($t) => $t->getAlias(), $fields->listTabularFields()), true), true);
$accounts = array_values(array_map(fn($u) => $u->getEmail(), $client->accountInformation()->listUsers()));
sort($accounts);
same('accounts', $accounts, ['ada@example.com', 'kim@example.com', 'omar@example.com']);

// People
$people = $client->employees();
$new = $people->createEmployee(new Model\PostNewEmployee(['first_name' => 'Jonas', 'last_name' => 'Weber', 'work_email' => 'jonas.h@example.com', 'department' => 'Workshop H', 'hire_date' => new DateTime('2024-02-01')]));
$id = $new['id'];
$jonas = $people->getEmployee($id, 'firstName,lastName,hireDate,department,status');
same('first name', $jonas['first_name'], 'Jonas');
same('status', $jonas['status'], 'Active');
$people->updateEmployee($id, ['preferredName' => 'Jon']);
same('preferred name', $people->getEmployee($id, 'preferredName')['preferred_name'], 'Jon');
// The library can't put its own model objects in an address, only arrays.
$found = $people->listEmployees(['displayName' => 'Jon Weber'], null, ['workEmail'], ['limit' => 5]);
same('found', array_map(fn($e) => [$e->getEmployeeId(), $e->getWorkEmail()], $found->getData()), [[$id, 'jonas.h@example.com']]);
same('directory', in_array('Jon Weber', array_map(fn($e) => $e['displayName'], $people->getEmployeesDirectory()->getEmployees()), true), true);

// Rows by date
$tables = $client->employeeTables();
$row = fn(array $values) => new Model\TableRowUpdate($values);
$tables->createTableRowV1($id, 'jobInfo', $row(['date' => new DateTime('2025-01-01'), 'department' => 'Workshop H']));
$tables->createTableRowV11($id, 'jobInfo', $row(['date' => new DateTime('2025-02-01')]));
$rows = $tables->getEmployeeTableData($id, 'jobInfo');
same('rows', count($rows), 3);
$last = end($rows)['id'];
$tables->updateTableRowV1($id, 'jobInfo', $last, $row(['department' => 'Workshop H']));
$tables->updateTableRowV11($id, 'jobInfo', $last, $row(['date' => new DateTime('2025-03-01')]));
$changes = $client->changeTracking();
same('changed', isset($changes->getChangedEmployeeIds($start)->getEmployees()[$id]), true);
same('changed rows', isset($changes->getChangedEmployeeTableData('jobInfo', $start)->getEmployees()[$id]), true);
$tables->deleteEmployeeTableRow($id, 'jobInfo', $last);
same('a row less', count($tables->getEmployeeTableData($id, 'jobInfo')), 2);

// Photos
$photos = $client->photos();
$photos->uploadEmployeePhoto((int) $id, fopen('/site/photo.png', 'r'));
// Without Async the library takes every answer for JSON: also a picture, and the empty one of a 204.
$photos->getEmployeePhotoAsync((int) $id, 'small')->wait();

// Employee files
$empFiles = $client->employeeFiles();
$empFiles->createEmployeeFileCategory(['Client Check H']);
$listedFiles = $empFiles->listEmployeeFiles($id);
$fileCatId = null;
foreach ($listedFiles->getCategories() as $fc) {
    if ($fc->getName() === 'Client Check H') {
        $fileCatId = $fc->getId();
    }
}
same('file category created', $fileCatId !== null, true);
$empFiles->uploadEmployeeFile($id, 'Check H.png', $fileCatId, new SplFileObject('/site/photo.png'), 'no');
$listedFiles = $empFiles->listEmployeeFiles($id);
$uploadedFileId = null;
$uploadedFileSize = null;
foreach ($listedFiles->getCategories() as $fc) {
    if ($fc->getId() === $fileCatId) {
        $uploadedFileId = $fc->getFiles()[0]->getId();
        $uploadedFileSize = $fc->getFiles()[0]->getSize();
    }
}
same('file uploaded', $uploadedFileId !== null, true);
same('file size', $uploadedFileSize, filesize('/site/photo.png'));
$empFiles->updateEmployeeFile((int) $id, (int) $uploadedFileId, new Model\EmployeeFileUpdate(['name' => 'Renamed H.png', 'share_with_employee' => 'yes']));
$empFiles->getEmployeeFileAsync((int) $id, (int) $uploadedFileId)->wait();
$empFiles->deleteEmployeeFile((int) $id, (int) $uploadedFileId);

// Holidays
$holidays = $client->holidays();
$day = $holidays->createCompanyHoliday(new Model\HolidayCreateCompanyHolidayRequestV1(['name' => "Founders' Day H", 'start_date' => new DateTime('2026-07-01'),
    'audience' => new Model\HolidayCompanyHolidayAudienceV1(['mode' => 'ALL_EMPLOYEES'])]));
$holidays->updateCompanyHoliday($day->getId(), new Model\HolidayUpdateCompanyHolidayRequestV1(['end_date' => new DateTime('2026-07-02')]));
same('last day', $holidays->getCompanyHoliday($day->getId())->getEndDate()->format('Y-m-d'), '2026-07-02');
$listed = $holidays->listCompanyHolidays('startDate ge 2026-06-01', 'startDate asc', null, 1, 5);
same('holidays', in_array($day->getId(), array_map(fn($h) => $h->getId(), $listed->getData()), true), true);
$holidays->deleteCompanyHolidayAsync($day->getId())->wait();

// Time off
$timeOff = $client->timeOff();
same('types', array_map(fn($t) => $t->getId(), $timeOff->listTimeOffTypes()->getTimeOffTypes()), [(string) $category]);
same('policies', array_map(fn($p) => $p->getId(), $timeOff->listTimeOffPolicies()), [$policy, $growing]);
$timeOff->assignTimeOffPoliciesV11((int) $id, [['timeOffPolicyId' => $policy, 'accrualStartDate' => null]]);
same('assigned', $timeOff->listEmployeeTimeOffPoliciesV11($id)[0]->getTimeOffPolicyId(), (string) $policy);
$timeOff->adjustTimeOffBalance((int) $id, new Model\AdjustTimeOffBalance(['date' => new DateTime('2026-01-01'), 'time_off_type_id' => $category, 'amount' => 12.5, 'note' => 'Agreed']));
$balance = $timeOff->getTimeOffBalance($id, null, '2026-12-31')[0];
same('balance', [$balance->getBalance(), $balance->getUnits()], ['12.50', 'days']);
$asked = $timeOff->createTimeOffRequest($id, new Model\TimeOffRequest([
    'status' => 'requested', 'start' => new DateTime('2026-07-06'), 'end' => new DateTime('2026-07-07'), 'time_off_type_id' => (string) $category,
    'amount' => 1.5, 'notes' => [new Model\TimeOffRequestNotesInner(['from' => 'employee', 'note' => 'By the sea'])],
]));
same('asked', [$asked->getStatus()->getStatus(), $asked->getAmount()->getAmount(), $asked->getNotes()->getEmployee()], ['requested', 1.5, 'By the sea']);
same('waits for', $asked->getApprovers()[0][0]->displayName, 'Omar Haddad');
$approver = connect(getenv('APPROVER_KEY'))->timeOff();
$waiting = $approver->listTimeOffRequests(null, null, 'approve', null, '2026-07-06', '2026-07-06');
same('waiting', array_map(fn($r) => [$r->getId(), $r->getEmployeeId(), $r->getActions()->getApprove()], $waiting), [[(string) $asked->getId(), $id, true]]);
$approver->updateTimeOffRequestStatus((string) $asked->getId(), new Model\Request(['status' => 'approved', 'note' => 'Enjoy']));
$done = $timeOff->listTimeOffRequests(null, null, 'view', $id, null, null, $start, null, 'approved');
same('approved', array_map(fn($r) => [$r->getId(), $r->getStatus()->getStatus(), $r->getNotes()->getManager()], $done), [[(string) $asked->getId(), 'approved', 'Enjoy']]);
$timeOff->createTimeOffHistoryAsync((int) $id, new Model\TimeOffHistory(['date' => new DateTime('2026-01-02'), 'event_type' => 'override', 'time_off_type_id' => $category, 'amount' => 1]))->wait();
same('taken', $timeOff->getTimeOffBalance($id, null, '2026-12-31')[0]->getBalance(), '12.00');
$following = (int) date('Y') + 1;
$timeOff->assignTimeOffPoliciesV11((int) $id, [['timeOffPolicyId' => $growing, 'accrualStartDate' => "$following-01-01"]]);
same('grows from', $timeOff->listEmployeeTimeOffPoliciesV11($id)[0]->getAccrualStartDate()->format('Y-m-d'), "$following-01-01");
$grown = $timeOff->getTimeOffBalance($id, null, "$following-12-31")[0];
same('next year', [$grown->getBalance(), $grown->getPolicyType()], ['24.00', 'accruing']);

// Who is away. A colleague doesn't learn the category, which would say why.
$monday = new DateTime('monday next week');
$friday = (clone $monday)->modify('+4 days');
$away = $timeOff->createTimeOffRequest($id, new Model\TimeOffRequest(['status' => 'approved', 'start' => $monday, 'end' => $friday, 'time_off_type_id' => (string) $category]));
[$from, $to] = [$monday->format('Y-m-d'), $friday->format('Y-m-d')];
same('away', array_map(fn($e) => [$e->getType(), $e->getEmployeeId(), $e->getStart()->format('Y-m-d')], $timeOff->listWhosOut(start: $from, end: $to)), [['timeOff', (int) $id, $from]]);
$colleague = connect(getenv('COLLEAGUE_KEY'))->timeOff();
foreach ([[$timeOff, $category], [$colleague, null]] as [$api, $kind]) {
    $out = $api->listWhosOutV1($from, $to, "employeeId eq $id", null, true);
    same('away for ' . ($kind ?? 'a colleague'), array_map(fn($o) => [$o->getId(), $o->getEmployeeId(), $o->getTimeOffTypeId(), $o->getEnd()->format('Y-m-d')], $out->getData()), [[(string) $away->getId(), (int) $id, $kind, $to]]);
    same('persons', count($out->getPersons()), 1);
}

// Goals
$goals = $client->goals();
$due = new DateTime('2030-12-31');
$owner = (int) $id;
same('may set', $goals->getGoalCreationPermission($id)->getCanCreateGoals(), true);
$simple = $goals->createGoal($id, new Model\CreateGoalRequest(['title' => 'Repair e-bikes', 'due_date' => $due, 'shared_with_employee_ids' => [$owner]]))->getGoal();
same('set', [$simple->getTitle(), $simple->getStatus(), $simple->getPercentComplete(), $simple->getDueDate()], ['Repair e-bikes', 'in_progress', 0, '2030-12-31']);
$reached = $goals->updateGoalProgress($id, $simple->getId(), new Model\UpdateGoalProgressRequest(['percent_complete' => 100, 'completion_date' => new DateTime('2026-01-15')]))->getGoal();
same('reached', [$reached->getStatus(), $reached->getCompletionDate()], ['completed', '2026-01-15T00:00:00Z']);
$steps = $goals->createGoal($id, new Model\CreateGoalRequest(['title' => 'First aid', 'due_date' => $due, 'shared_with_employee_ids' => [$owner],
    'milestones' => array_map(fn($t) => new Model\CreateGoalRequestMilestonesInner(['title' => $t]), ['Course', 'Exam'])]))->getGoal();
$goal = $steps->getId();
[$first, $second] = $steps->getMilestones();
$half = $goals->updateGoalMilestoneProgress($id, $goal, (string) $first->getId(), new Model\UpdateGoalMilestoneProgressRequest(['complete' => true]))->getGoal();
same('half', [$half->getPercentComplete(), $half->getMilestones()[1]->getCompletedDateTime()], [50, null]);
$changed = $goals->updateGoalV11($id, $goal, new Model\UpdateEmployeeGoalV11(['title' => 'First aid course', 'due_date' => $due, 'shared_with_employee_ids' => [$owner],
    'milestones_enabled' => true, 'deleted_milestone_ids' => [$second->getId()], 'milestones' => [new Model\UpdateEmployeeGoalV11MilestonesInner(['title' => 'Refresh'])]]))->getGoal();
same('changed', [$changed->getTitle(), array_map(fn($m) => $m->getTitle(), $changed->getMilestones())], ['First aid course', ['Course', 'Refresh']]);
$kim = $goals->listGoalShareOptions($id, 'Lund')->getPersons()[0];
same('Kim', [$kim->getDisplayFirstName(), $kim->getLastName()], ['Kim', 'Lund']);
$shared = $goals->updateGoalSharing($id, $goal, new Model\UpdateGoalSharingRequest(['shared_with_employee_ids' => [$owner, $kim->getEmployeeId()]]))->getGoal();
same('shared', $shared->getSharedWithEmployeeIds(), [$owner, $kim->getEmployeeId()]);
$theirs = connect(getenv('COLLEAGUE_KEY'))->goals();
$written = $theirs->createGoalComment($id, $goal, new Model\CreateGoalCommentRequest(['text' => 'I can help']))->getId();
$theirs->updateGoalComment($id, $goal, $written, new Model\UpdateGoalCommentRequest(['text' => 'I can help in June']));
same('comments', array_map(fn($c) => [$c->getText(), $c->getCanEdit(), $c->getCanDelete()], $goals->listGoalComments($id, $goal)->getComments()), [['I can help in June', false, true]]);
$one = $theirs->getGoalAggregate($id, $goal);
same('one goal', [$one->getGoal()->getId(), $one->getCanAlign(), count($one->getComments()), count($one->getPersons())], [$goal, false, 1, 2]);
$theirs->deleteGoalCommentAsync($id, $goal, $written)->wait();
same('may align with', $goals->getAlignableGoalOptions($id)->getAlignsWithOptions(), []);
same('closed', $goals->closeGoal($id, $goal, new Model\CloseGoalRequest(['comment' => 'No longer needed']))->getGoal()->getStatus(), 'closed');
same('counts', array_map(fn($f) => [$f->getId(), $f->getCount()], $goals->getGoalsFiltersV12($id)->getFilters()), [['status-inProgress', 0], ['status-completed', 1], ['status-closed', 1]]);
$every = $goals->getGoalsAggregateV12($id, 'status-all');
same('everything', [count($every->getGoals()), $every->getSelectedFilter()], [2, 'status-all']);
same('open again', $goals->reopenGoal($id, $goal)->getGoal()->getStatus(), 'in_progress');
same('closed without a comment', $goals->closeGoal($id, $goal)->getGoal()->getStatus(), 'closed');
$goals->deleteGoalAsync($id, $goal)->wait();
same('left', array_map(fn($g) => $g->getId(), $goals->listGoals($id, 'status-all')->getGoals()), [$simple->getId()]);
// Custom fields and custom tables
$cf = $client->customFields();
same('custom types', in_array('text', array_map(fn($t) => $t->getType(), $cf->listCustomFieldTypes()->getTypes()), true), true);
$shirt = $cf->createPublicCustomField(new Model\CustomFieldRequest(['name' => 'Shirt Size H', 'type' => 'list', 'tab' => 1, 'section' => 1, 'options' => ['S', 'M']]));
$shirtId = (string) $shirt->getId();
same('list custom fields', in_array($shirtId, array_map(fn($f) => $f->getId(), $cf->listCustomFields()->getData()), true), true);
same('get custom field', $cf->getCustomField($shirtId)->getName(), 'Shirt Size H');
$cf->editPublicCustomField($shirtId, new Model\CustomFieldRequest(['name' => 'Tee Size H', 'tab' => 1, 'section' => 1]));
$addedOpt = $cf->addCustomFieldListValue($shirtId, new Model\AddCustomFieldListValueRequest(['option' => 'L']));
$optId = $addedOpt->getId();
$cf->editCustomFieldListValue($shirtId, $optId, new Model\ChangeCustomFieldListValueRequest(['option' => 'XL']));
same('list values', in_array('XL', array_map(fn($v) => $v->getDisplay(), $cf->listCustomFieldListValues($shirtId)->getValues()), true), true);
$cf->deleteCustomFieldListValueAsync($shirtId, $optId)->wait();
$cf->archivePublicCustomField($shirtId);
same('archived', in_array($shirtId, array_map(fn($f) => $f->getId(), $cf->listArchivedCustomFields()->getData()), true), true);
$cf->unarchivePublicCustomFields(new Model\UnarchiveCustomFieldsRequest(['custom_fields' => [$shirt->getId()], 'tab' => 1, 'section' => 1]));

$ct = $client->customTables();
$certs = $ct->createPublicCustomTable(new Model\CustomTableRequest([
    'name' => 'Certs H', 'type' => 'grid', 'tab' => 1,
    'columns' => [new Model\CustomTableFieldRequest(['name' => 'Title', 'type' => 'text']), new Model\CustomTableFieldRequest(['name' => 'Issuer', 'type' => 'text'])],
]));
$certsId = (string) $certs->getId();
same('list custom tables', in_array($certsId, array_map(fn($t) => $t->getId(), $ct->listCustomTables()->getData()), true), true);
same('get custom table', $ct->getCustomTable($certsId)->getName(), 'Certs H');
$ct->updatePublicCustomTable($certsId, new Model\CustomTableRequest(['name' => 'Certifications H', 'sort_order_direction' => 'desc']));
$extraCol = $ct->createPublicCustomTableField($certsId, new Model\CustomTableFieldRequest(['name' => 'Note', 'type' => 'text']));
$fieldsList = $certs->getFields();
$ct->reorderPublicCustomTableFields($certsId, new Model\ReorderCustomTableFieldsRequest(['columns' => [$extraCol->getId(), $fieldsList[1]->getId(), $fieldsList[0]->getId()]]));
$ct->deletePublicCustomTableFieldAsync($certsId, (string) $extraCol->getId())->wait();

// Hiring
$hiring = $client->applicantTracking();
$town = null;
foreach ($fields->listListFields() as $list) {
    if ($list->getAlias() === 'location') {
        $town = (string) $list->getFieldId();
    }
}
$towns = $fields->updateListFieldValues($town, new Model\ListFieldValues(['options' => [new Model\ListFieldValuesOptionsInner(['value' => 'Porto H'])]]))->getOptions();
$porto = (int) array_values(array_filter($towns, fn($o) => $o->getName() === 'Porto H'))[0]->getId();
same('may lead', in_array($owner, array_map(fn($one) => $one->getEmployeeId(), $hiring->getHiringLeads()), true), true);
same('locations', in_array(['Porto H', null], array_map(fn($one) => [$one->getName(), $one->getCity()], $hiring->listCompanyLocations()), true), true);
$made = $hiring->createJobOpening('Bike mechanic H', 'Open', $owner, 'Full-time', '<p>You will</p><ul><li>repair bikes</li></ul>', 'Workshop H', 'Mid-level', '20 EUR an hour', $porto, 'required');
same('made', $made->getResult(), 'success');
$opening = array_values(array_filter($hiring->getJobSummaries('Open', null, 'title', 'ASC'), fn($one) => $one->getId() === (int) $made->getJobOpeningId()))[0];
same('the opening', [$opening->getTitle()->getLabel(), $opening->getStatus()->getLabel(), $opening->getLocation()['id'], $opening->getHiringLead()['employeeId'], $opening->getTotalApplicantsCount()],
    ['Bike mechanic H', 'Open', $porto, $owner, 0]);

// What goes wrong
foreach ([
    'nobody' => [404, fn() => $people->getEmployee('999999', 'firstName')],
    'a goal without its owner' => [400, fn() => $goals->updateGoalV11($id, $simple->getId(), new Model\UpdateEmployeeGoalV11(['title' => 'X', 'due_date' => $due, 'shared_with_employee_ids' => [$kim->getEmployeeId()]]))],
    'a goal of someone else' => [403, fn() => $theirs->listGoals($id)],
    'hiring as a colleague' => [403, fn() => connect(getenv('COLLEAGUE_KEY'))->applicantTracking()->getHiringLeads()],
    'a wrong key' => [401, fn() => connect('serenehr_wrong')->fieldMetadata()->listFields()],
] as $what => [$status, $call]) {
    try {
        $call();
    } catch (ApiException $e) {
        same($what, $e->getCode(), $status);
        continue;
    }
    throw new Exception("$what: no error");
}
echo "done\n";
