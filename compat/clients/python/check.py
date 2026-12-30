"""Uses BambooHR's Python library, as it is published, against SereneHR.

The only thing about SereneHR here is the address. clients_test.go starts the server, and
checks that every operation that SereneHR has was used.
"""

import base64
import json
import os
from datetime import date, datetime, timedelta, timezone

from bamboohr_sdk.client import BambooHRClient
from bamboohr_sdk.exceptions import ApiException
from bamboohr_sdk.models import (
    AddCustomFieldListValueRequest,
    AdjustTimeOffBalance,
    AssignTimeOffPoliciesV11RequestInner,
    CloseGoalRequest,
    CreateGoalCommentRequest,
    CreateGoalRequest,
    CreateGoalRequestMilestonesInner,
    ChangeCustomFieldListValueRequest,
    CustomFieldRequest,
    CustomTableFieldRequest,
    CustomTableRequest,
    CustomTableRequestTab,
    Employee,
    EmployeeCursorPaginationQueryObject,
    EmployeeFileUpdate,
    GetEmployeesFilterRequestObject,
    HolidayCompanyHolidayAudienceV1,
    HolidayCreateCompanyHolidayRequestV1,
    HolidayUpdateCompanyHolidayRequestV1,
    ListFieldValues,
    ListFieldValuesOptionsInner,
    PostNewEmployee,
    ReorderCustomTableFieldsRequest,
    Request,
    TableRowUpdate,
    TimeOffHistory,
    TimeOffRequest,
    TimeOffRequestDatesInner,
    UpdateEmployeeGoalV11,
    UpdateEmployeeGoalV11MilestonesInner,
    UpdateGoalCommentRequest,
    UpdateGoalMilestoneProgressRequest,
    UpdateGoalProgressRequest,
    UpdateGoalSharingRequest,
    TimeOffRequestNotesInner,
    UnarchiveCustomFieldsRequest,
)


def same(what, got, wanted):
    if got != wanted:
        raise AssertionError(f"{what}: got {got!r}, wanted {wanted!r}")


def connect(key):
    return BambooHRClient().with_api_key(key).with_host(os.environ["SITE"]).with_retries(0).build()


client = connect(os.environ["API_KEY"])
policy, category, growing = int(os.environ["POLICY"]), int(os.environ["CATEGORY"]), int(os.environ["GROWING"])
start = datetime(2020, 1, 1, tzinfo=timezone.utc)

# What there is
fields = client.field_metadata()
names = {f.alias: f for f in fields.list_fields()}
same("a field", names["firstName"].name, "First Name")
lists = {one.alias: one for one in fields.list_list_fields()}
changed = fields.update_list_field_values(
    str(lists["department"].field_id), ListFieldValues(options=[ListFieldValuesOptionsInner(value="Workshop P")])
)
same("a new department", changed.options[-1].name, "Workshop P")
same("tables", "jobInfo" in [t.alias for t in fields.list_tabular_fields()], True)
same("accounts", sorted(u.email for u in client.account_information().list_users().values()), ["ada@example.com", "kim@example.com", "omar@example.com"])

# People
people = client.employees()
new = people.create_employee(
    PostNewEmployee(firstName="Mei", lastName="Tanaka", workEmail="mei.p@example.com", department="Workshop P", hireDate=date(2024, 2, 1))
)
mei = people.get_employee(new.id, fields="firstName,lastName,hireDate,department,status")
same("first name", mei.first_name, "Mei")
same("status", mei.status, "Active")
people.update_employee(new.id, Employee.from_dict({"preferredName": "May"}))
same("preferred name", people.get_employee(new.id, fields="preferredName").preferred_name, "May")
found = people.list_employees(
    filter=GetEmployeesFilterRequestObject(displayName="May"), fields=["workEmail"], page=EmployeeCursorPaginationQueryObject(limit=5)
)
same("found", [(e.employee_id, e.work_email) for e in found.data], [(new.id, "mei.p@example.com")])
same("directory", "May Tanaka" in [e["displayName"] for e in people.get_employees_directory().employees], True)

# Rows by date
tables = client.employee_tables()
tables.create_table_row_v1(new.id, "jobInfo", TableRowUpdate.from_dict({"date": "2025-01-01", "department": "Workshop P"}))
tables.create_table_row_v11(new.id, "compensation", TableRowUpdate.from_dict({"date": "2025-01-01", "rate": "50000 USD", "type": "Salary", "paidPer": "Year"}))
pay = tables.get_employee_table_data(new.id, "compensation")
same("pay", pay[0].additional_properties["rate"], "50000.00 USD")
tables.update_table_row_v1(new.id, "compensation", pay[0].id, TableRowUpdate.from_dict({"rate": "51000 USD"}))
tables.update_table_row_v11(new.id, "compensation", pay[0].id, TableRowUpdate.from_dict({"comment": "Corrected"}))
same("corrected", tables.get_employee_table_data(new.id, "compensation")[0].comment, "Corrected")
changes = client.change_tracking()
same("changed", new.id in changes.get_changed_employee_ids(start).employees, True)
same("changed rows", new.id in changes.get_changed_employee_table_data("compensation", start).employees, True)
tables.delete_employee_table_row(new.id, "compensation", pay[0].id)
same("no pay", tables.get_employee_table_data(new.id, "compensation"), [])

# Photos
photos = client.photos()
# Without the type, the library sends JSON without the photo.
photos.upload_employee_photo(int(new.id), "/site/photo.png", _content_type="multipart/form-data")
picture = photos.get_employee_photo(int(new.id), "small")
same("photo", base64.b64decode(json.loads(picture.raw_data)["fileBase64"])[:2], b"\xff\xd8")

# Employee files
emp_files = client.employee_files()
emp_files.create_employee_file_category(["Client Check P"])
listed_files = emp_files.list_employee_files(new.id)
cat_id = next(c.id for c in listed_files.categories if c.name == "Client Check P")
emp_files.upload_employee_file(
    new.id,
    file="/site/photo.png",
    category=cat_id,
    file_name="Check P.png",
    share="no",
    _content_type="multipart/form-data",
)
listed_files = emp_files.list_employee_files(new.id)
uploaded_file = next(c.files[0] for c in listed_files.categories if c.id == cat_id)
same("file name", uploaded_file.name, "Check P.png")
same("file size", uploaded_file.size, os.path.getsize("/site/photo.png"))
emp_files.update_employee_file(int(new.id), uploaded_file.id, EmployeeFileUpdate(name="Renamed P.png", share_with_employee="yes"))
downloaded = emp_files.get_employee_file(int(new.id), uploaded_file.id)
same("file bytes", len(downloaded), os.path.getsize("/site/photo.png"))
emp_files.delete_employee_file(int(new.id), uploaded_file.id)

# Holidays
holidays = client.holidays()
day = holidays.create_company_holiday(
    HolidayCreateCompanyHolidayRequestV1(name="Founders' Day P", startDate=date(2026, 7, 1), audience=HolidayCompanyHolidayAudienceV1(mode="ALL_EMPLOYEES"))
)
day = holidays.update_company_holiday(day.id, HolidayUpdateCompanyHolidayRequestV1(endDate=date(2026, 7, 2)))
same("last day", holidays.get_company_holiday(day.id).end_date, date(2026, 7, 2))
listed = holidays.list_company_holidays(filter="startDate ge 2026-06-01", page_size=5)
same("holidays", day.id in [h.id for h in listed.data], True)
holidays.delete_company_holiday(day.id)

# Time off
time_off = client.time_off()
same("types", [t.id for t in time_off.list_time_off_types().time_off_types], [str(category)])
same("policies", [p.id for p in time_off.list_time_off_policies()], [policy, growing])
time_off.assign_time_off_policies_v11(int(new.id), [AssignTimeOffPoliciesV11RequestInner(timeOffPolicyId=policy, accrualStartDate=None)])
same("assigned", time_off.list_employee_time_off_policies_v11(new.id)[0].time_off_policy_id, str(policy))
time_off.adjust_time_off_balance(int(new.id), AdjustTimeOffBalance(date=date(2026, 1, 1), timeOffTypeId=category, amount=12.5, note="Agreed"))
balance = time_off.get_time_off_balance(new.id, end=date(2026, 12, 31))[0]
same("balance", (balance.balance, balance.units), ("12.50", "days"))
monday, tuesday = date(2026, 7, 6), date(2026, 7, 7)
asked = time_off.create_time_off_request(new.id, TimeOffRequest(
    status="requested", start=monday, end=tuesday, timeOffTypeId=str(category),
    dates=[TimeOffRequestDatesInner(ymd=monday, amount=1), TimeOffRequestDatesInner(ymd=tuesday, amount=0.5)],
    notes=[TimeOffRequestNotesInner(**{"from": "employee", "note": "By the sea"})],
))
same("asked", (asked.status.status, asked.amount.amount, asked.dates, asked.notes.employee), ("requested", 1.5, {"2026-07-06": 1, "2026-07-07": 0.5}, "By the sea"))
same("waits for", [p.display_name for p in asked.approvers[0]], ["Omar Haddad"])
approver = connect(os.environ["APPROVER_KEY"]).time_off()
waiting = approver.list_time_off_requests(action="approve", start=monday, end=monday)
same("waiting", [(r.id, r.employee_id, r.actions.approve) for r in waiting], [(str(asked.id), new.id, True)])
approver.update_time_off_request_status(str(asked.id), Request(status="approved", note="Enjoy"))
listed = time_off.list_time_off_requests(updated_since=start, status="approved", employee_id=new.id)
same("approved", [(r.id, r.status.status, r.notes.manager) for r in listed], [(str(asked.id), "approved", "Enjoy")])
time_off.create_time_off_history(int(new.id), TimeOffHistory(date=date(2026, 1, 2), eventType="override", timeOffTypeId=category, amount=1))
same("taken", time_off.get_time_off_balance(new.id, end=date(2026, 12, 31))[0].balance, "12.00")
following = date.today().year + 1
time_off.assign_time_off_policies_v11(int(new.id), [AssignTimeOffPoliciesV11RequestInner(timeOffPolicyId=growing, accrualStartDate=date(following, 1, 1))])
same("grows from", time_off.list_employee_time_off_policies_v11(new.id)[0].accrual_start_date, date(following, 1, 1))
grown = time_off.get_time_off_balance(new.id, end=date(following, 12, 31))[0]
same("next year", (grown.balance, grown.policy_type), ("24.00", "accruing"))

# Who is away. A colleague doesn't learn the category, which would say why.
monday = date.today() + timedelta(days=14 - date.today().weekday())
friday = monday + timedelta(days=4)
away = time_off.create_time_off_request(new.id, TimeOffRequest(status="approved", start=monday, end=friday, timeOffTypeId=str(category)))
same("away", [(e.type, e.employee_id, e.start, e.end) for e in time_off.list_whos_out(start=monday, end=friday)], [("timeOff", int(new.id), monday, friday)])
colleague = connect(os.environ["COLLEAGUE_KEY"]).time_off()
for who, api, kind in (("the administrator", time_off, category), ("a colleague", colleague, None)):
    out = api.list_whos_out_v1(start=monday, end=friday, filter=f"employeeId eq {new.id}", include_persons=True)
    same(f"away for {who}", [(o.id, o.employee_id, o.time_off_type_id, o.start, o.end) for o in out.data], [(str(away.id), int(new.id), kind, monday, friday)])
    same(f"persons for {who}", (list(out.persons), out.meta.total_items), ([new.id], 1))

# Goals
goals = client.goals()
owner = int(new.id)
due = date(2030, 12, 31)
same("may set", goals.get_goal_creation_permission(new.id).can_create_goals, True)
simple = goals.create_goal(new.id, CreateGoalRequest(title="Repair e-bikes", dueDate=due, sharedWithEmployeeIds=[owner])).goal
same("set", (simple.title, simple.status, simple.percent_complete, simple.due_date, simple.milestones), ("Repair e-bikes", "in_progress", 0, "2030-12-31", None))
reached = goals.update_goal_progress(new.id, simple.id, UpdateGoalProgressRequest(percentComplete=100, completionDate=date(2026, 1, 15))).goal
same("reached", (reached.status, reached.completion_date), ("completed", "2026-01-15T00:00:00Z"))
steps = goals.create_goal(new.id, CreateGoalRequest(title="First aid", dueDate=due, sharedWithEmployeeIds=[owner], milestones=[CreateGoalRequestMilestonesInner(title=t) for t in ("Course", "Exam")])).goal
half = goals.update_goal_milestone_progress(new.id, steps.id, str(steps.milestones[0].id), UpdateGoalMilestoneProgressRequest(complete=True)).goal
same("half", (half.percent_complete, half.milestones[0].completed_date_time is None, half.milestones[1].completed_date_time), (50, False, None))
changed = goals.update_goal_v11(new.id, steps.id, UpdateEmployeeGoalV11(
    title="First aid course", dueDate=due, sharedWithEmployeeIds=[owner], milestonesEnabled=True, deletedMilestoneIds=[steps.milestones[1].id],
    milestones=[UpdateEmployeeGoalV11MilestonesInner(title="Refresh")],
)).goal
same("changed", (changed.title, [m.title for m in changed.milestones]), ("First aid course", ["Course", "Refresh"]))
kim = goals.list_goal_share_options(new.id, "Lund").persons[0]
same("Kim", (kim.display_first_name, kim.last_name), ("Kim", "Lund"))
shared = goals.update_goal_sharing(new.id, steps.id, UpdateGoalSharingRequest(sharedWithEmployeeIds=[owner, kim.employee_id])).goal
same("shared", shared.shared_with_employee_ids, [owner, kim.employee_id])
theirs = connect(os.environ["COLLEAGUE_KEY"]).goals()
written = theirs.create_goal_comment(new.id, steps.id, CreateGoalCommentRequest(text="I can help"))
theirs.update_goal_comment(new.id, steps.id, written.id, UpdateGoalCommentRequest(text="I can help in June"))
same("comments", [(c.text, c.can_edit, c.can_delete) for c in goals.list_goal_comments(new.id, steps.id).comments], [("I can help in June", False, True)])
one = theirs.get_goal_aggregate(new.id, steps.id)
same("one goal", (one.goal.id, one.can_align, len(one.comments), len(one.persons)), (steps.id, False, 1, 2))
theirs.delete_goal_comment(new.id, steps.id, written.id)
same("may align with", goals.get_alignable_goal_options(new.id).aligns_with_options, [])
same("closed", goals.close_goal(new.id, steps.id, CloseGoalRequest(comment="No longer needed")).goal.status, "closed")
same("counts", {f.id: f.count for f in goals.get_goals_filters_v12(new.id).filters}, {"status-inProgress": 0, "status-completed": 1, "status-closed": 1})
every = goals.get_goals_aggregate_v12(new.id, filter="status-all")
same("everything", (len(every.goals), every.selected_filter, sorted(c.comment_count for c in every.comments)), (2, "status-all", [0, 1]))
same("open again", goals.reopen_goal(new.id, steps.id).goal.status, "in_progress")
same("closed without a comment", goals.close_goal(new.id, steps.id).goal.status, "closed")
goals.delete_goal(new.id, steps.id)
same("left", [g.id for g in goals.list_goals(new.id, filter="status-all").goals], [simple.id])
# Custom fields and custom tables
cf = client.custom_fields()
same("custom types", "text" in [t.type for t in cf.list_custom_field_types().types], True)
shirt = cf.create_public_custom_field(CustomFieldRequest(name="Shirt Size P", type="list", tab=1, section=1, options=["S", "M"]))
same("list custom fields", str(shirt.id) in [f.id for f in cf.list_custom_fields().data], True)
same("get custom field", cf.get_custom_field(str(shirt.id)).name, "Shirt Size P")
cf.edit_public_custom_field(str(shirt.id), CustomFieldRequest(name="Tee Size P", tab=1, section=1))
added_opt = cf.add_custom_field_list_value(str(shirt.id), AddCustomFieldListValueRequest(option="L"))
opt_id = added_opt.actual_instance.id
cf.edit_custom_field_list_value(str(shirt.id), opt_id, ChangeCustomFieldListValueRequest(option="XL"))
same("list values", "XL" in [v.display for v in cf.list_custom_field_list_values(str(shirt.id)).values], True)
cf.delete_custom_field_list_value(str(shirt.id), opt_id)
cf.archive_public_custom_field(str(shirt.id))
same("archived", str(shirt.id) in [f.id for f in cf.list_archived_custom_fields().data], True)
cf.unarchive_public_custom_fields(UnarchiveCustomFieldsRequest(customFields=[shirt.id], tab=1, section=1))

ct = client.custom_tables()
certs = ct.create_public_custom_table(CustomTableRequest(
    name="Certs P", type="grid", tab=CustomTableRequestTab(1),
    columns=[CustomTableFieldRequest(name="Title", type="text"), CustomTableFieldRequest(name="Issuer", type="text")],
))
same("list custom tables", str(certs.id) in [t.id for t in ct.list_custom_tables().data], True)
same("get custom table", ct.get_custom_table(str(certs.id)).name, "Certs P")
ct.update_public_custom_table(str(certs.id), CustomTableRequest(name="Certifications P", sortOrderDirection="desc"))
extra_col = ct.create_public_custom_table_field(str(certs.id), CustomTableFieldRequest(name="Note", type="text"))
ct.reorder_public_custom_table_fields(str(certs.id), ReorderCustomTableFieldsRequest(columns=[extra_col.id, certs.fields[1].id, certs.fields[0].id]))
ct.delete_public_custom_table_field(str(certs.id), str(extra_col.id))

# Hiring
hiring = client.applicant_tracking()
towns = fields.update_list_field_values(str(lists["location"].field_id), ListFieldValues(options=[ListFieldValuesOptionsInner(value="Porto P")]))
porto = next(int(o.id) for o in towns.options if o.name == "Porto P")
same("may lead", next(one.preferred_full_name for one in hiring.get_hiring_leads() if one.employee_id == owner), "May Tanaka")
same("locations", [(one.name, one.city, one.country.name) for one in hiring.list_company_locations() if one.id == str(porto)], [("Porto P", None, None)])
made = hiring.create_job_opening(
    posting_title="Bike mechanic P", job_status="Open", hiring_lead=owner, employment_type="Full-time", job_description="<p>You will</p><ul><li>repair bikes</li></ul>",
    department="Workshop P", minimum_experience="Mid-level", compensation="20 EUR an hour", job_location=porto, application_question_resume="required",
)
same("made", made.result, "success")
opening = next(one for one in hiring.get_job_summaries(status_groups="Open", sort_by="title", sort_order="ASC") if one.id == int(made.job_opening_id))
same("the opening", (opening.title.label, opening.status.label, opening.department.label, opening.location.id, opening.hiring_lead.employee_id, opening.total_applicants_count),
     ("Bike mechanic P", "Open", "Workshop P", porto, owner, 0))
same("no draft", [one.id for one in hiring.get_job_summaries(status_groups="Draft") if one.id == opening.id], [])

# What goes wrong
for what, status, call in (
    ("nobody", 404, lambda: people.get_employee("999999", fields="firstName")),
    ("a goal without its owner", 400, lambda: goals.update_goal_v11(new.id, simple.id, UpdateEmployeeGoalV11(title="X", dueDate=due, sharedWithEmployeeIds=[kim.employee_id]))),
    ("a goal of someone else", 403, lambda: theirs.list_goals(new.id)),
    ("hiring as a colleague", 403, lambda: connect(os.environ["COLLEAGUE_KEY"]).applicant_tracking().get_hiring_leads()),
    ("a wrong key", 401, lambda: connect("serenehr_wrong").field_metadata().list_fields()),
):
    try:
        call()
    except ApiException as e:
        same(what, e.status, status)
    else:
        raise AssertionError(f"{what}: no error")
print("done")
