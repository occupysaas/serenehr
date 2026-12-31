package bamboohr

// ListNames are the fields that BambooHR's operation "list-employees" can give, from the description in
// its MIT-licensed libraries: BambooHR/bhr-api-python, commit fc42f13a26808132c8adea7d199c853cfb6eee48.
var ListNames = []string{
	"firstName", "lastName", "preferredName", "photoUrl", "jobTitleName", "status", "addressLine1", "addressLine2",
	"age", "allergies", "bestEmail", "birthDate", "birthplace", "citizenship", "citizenshipId", "city", "compensationChangeReason",
	"compensationChangeReasonId", "compensationComment", "compensationEffectiveDate", "compensationEndDate",
	"contractEndDate", "country", "countryId", "departmentId", "departmentName", "dietaryRestrictions", "displayName",
	"divisionId", "divisionName", "eeoJobCategory", "eeoJobCategoryId", "ein", "eligibleForRehire", "eligibleForRehireId",
	"employeeName", "employeeNumber", "employmentStatusComment", "employmentStatusEffectiveDate", "employmentStatusId",
	"employmentStatusName", "employmentType", "employmentTypeId", "ethnicity", "ethnicityId", "facebookUrl",
	"finalDoseAdministrationDate", "finalPayDate", "firstNameLastName", "firstNameMiddleInitial", "flsaCode",
	"flsaCodeId", "gender", "genderIdentity", "genderIdentityId", "hireDate", "homeEmail", "homePhone", "hoursPerPayCycle",
	"instagramUrl", "isManager", "jacketSize", "jacketSizeId", "jobInformationEffectiveDate", "jobTitleId", "linkedinUrl",
	"locationId", "locationName", "maritalStatus", "middleInitial", "middleName", "mobilePhone", "nationalId",
	"nationalInsuranceCategory", "nationalInsuranceCategoryId", "nationality", "nationalityId", "nickName", "nin",
	"noticePeriod", "noticePeriodId", "originalHireDate", "overtime", "overtimeRate", "paidPer", "payRate", "paySchedule",
	"payScheduleId", "payType", "pinterestUrl", "preferredNameLastName", "probationEndDate", "pronouns", "pronounsId",
	"proofOfVaccination", "reportsToId", "reportsToName", "secondaryLanguage", "shirtSize", "shirtSizeId", "sin",
	"skypeUsername", "ssn", "state", "stateId", "taxTypeId", "teams", "tenure", "terminationDate", "terminationReason",
	"terminationReasonId", "terminationRegrettable", "terminationRegrettableId", "terminationType", "terminationTypeId",
	"timezone", "tShirtSize", "tShirtSizeId", "twitterUrl", "userId", "vaccinationStatus", "vaccinationStatusId",
	"vaccineReceived", "vaccineReceivedId", "veteranStatus", "veteranStatusId", "workEmail", "workPhone", "workPhoneExtension",
	"zipcode",
}
