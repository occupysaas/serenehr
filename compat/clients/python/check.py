"""Uses BambooHR's Python library, as it is published, against SereneHR.

The only thing about SereneHR here is the address. clients_test.go starts the server, and
checks that every operation that SereneHR has was used.
"""

import base64
import json
import os
from datetime import date, datetime, timezone

from bamboohr_sdk.client import BambooHRClient
from bamboohr_sdk.exceptions import ApiException
from bamboohr_sdk.models import (
    AdjustTimeOffBalance,
    AssignTimeOffPoliciesV11RequestInner,
    Employee,
    EmployeeCursorPaginationQueryObject,
    GetEmployeesFilterRequestObject,
    HolidayCompanyHolidayAudienceV1,
    HolidayCreateCompanyHolidayRequestV1,
    HolidayUpdateCompanyHolidayRequestV1,
    ListFieldValues,
    ListFieldValuesOptionsInner,
    PostNewEmployee,
    TableRowUpdate,
)


def same(what, got, wanted):
    if got != wanted:
        raise AssertionError(f"{what}: got {got!r}, wanted {wanted!r}")


def connect(key):
    return BambooHRClient().with_api_key(key).with_host(os.environ["SITE"]).with_retries(0).build()


client = connect(os.environ["API_KEY"])
policy, category = int(os.environ["POLICY"]), int(os.environ["CATEGORY"])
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
same("accounts", [u.email for u in client.account_information().list_users().values()], ["ada@example.com"])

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
same("policies", [p.id for p in time_off.list_time_off_policies()], [policy])
time_off.assign_time_off_policies_v11(int(new.id), [AssignTimeOffPoliciesV11RequestInner(timeOffPolicyId=policy, accrualStartDate=None)])
same("assigned", time_off.list_employee_time_off_policies_v11(new.id)[0].time_off_policy_id, str(policy))
time_off.adjust_time_off_balance(int(new.id), AdjustTimeOffBalance(date=date(2026, 1, 1), timeOffTypeId=category, amount=12.5, note="Agreed"))
balance = time_off.get_time_off_balance(new.id, end=date(2026, 12, 31))[0]
same("balance", (balance.balance, balance.units), ("12.50", "days"))

# What goes wrong
for what, status, call in (
    ("nobody", 404, lambda: people.get_employee("999999", fields="firstName")),
    ("a wrong key", 401, lambda: connect("serenehr_wrong").field_metadata().list_fields()),
):
    try:
        call()
    except ApiException as e:
        same(what, e.status, status)
    else:
        raise AssertionError(f"{what}: no error")
print("done")
